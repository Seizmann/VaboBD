//go:build integration

package admin

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

// Trainer apply (step 17): verified-only, message bounds, own sample
// post, one pending at a time, admin notification, then the existing
// admin approve endpoint flips trainer_status to approved.

func TestIntegrationTrainerApplyFlow(t *testing.T) {
	pool, app, password := setup(t)
	ctx := context.Background()

	adminC, adminID, _ := signupVerified(t, pool, app, "tpad", password)
	setRole(t, pool, adminID, "admin")
	enableTOTP(t, adminC)

	applicantC, applicantID, _ := signupVerified(t, pool, app, "tpap", password)
	otherC, otherID, _ := signupVerified(t, pool, app, "tpot", password)
	_ = otherC

	// No application yet: 200 with application null.
	status, body, _ := applicantC.do("GET", "/api/v1/me/trainer-application", "")
	if status != 200 || body["application"] != nil {
		t.Fatalf("no application yet: %d %v", status, body)
	}
	// Guest cannot apply or read.
	guest := &client{t: t, app: app}
	if status, _, _ := guest.do("POST", "/api/v1/me/trainer-application",
		`{"message":"I write about technology every week for readers."}`); status != 401 {
		t.Fatalf("guest apply status=%d want 401", status)
	}

	// Unverified user: 403 email_not_verified.
	unverifiedC := &client{t: t, app: app}
	uname := "tpun" + runSuffix
	status, body, _ = unverifiedC.do("POST", "/api/v1/auth/signup", fmt.Sprintf(
		`{"email":%q,"username":%q,"display_name":"Unverified","password":%q}`,
		uname+"@example.com", uname, password))
	if status != 201 {
		t.Fatalf("unverified signup: %d %v", status, body)
	}
	status, body, _ = unverifiedC.do("POST", "/api/v1/me/trainer-application",
		`{"message":"I write about technology every week for readers."}`)
	if status != 403 || errCode(body) != "email_not_verified" {
		t.Fatalf("unverified apply: %d %v", status, body)
	}

	// Message bounds: too short and too long are 400.
	if status, body, _ := applicantC.do("POST", "/api/v1/me/trainer-application",
		`{"message":"too short"}`); status != 400 || errCode(body) != "invalid_input" {
		t.Fatalf("short message: %d %v", status, body)
	}
	long := strings.Repeat("a", 2001)
	if status, _, _ := applicantC.do("POST", "/api/v1/me/trainer-application",
		fmt.Sprintf(`{"message":%q}`, long)); status != 400 {
		t.Fatalf("long message status=%d want 400", status)
	}

	// Sample post must be the applicant's own.
	makePost := func(authorID string) string {
		var id string
		slug := "trainer-sample-" + randHex(t, 6)
		err := pool.QueryRow(ctx, `
			insert into posts (author_id, category_id, title, slug, status, published_at)
			select $1::uuid, id, 'Sample post', $2, 'published', now()
			from categories where slug = 'tips-and-tricks'
			returning id::text`, authorID, slug).Scan(&id)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	otherPostID := makePost(otherID)
	ownPostID := makePost(applicantID)
	msg := "I write Bangla technology explainers every week and want to earn as a Trainer."
	if status, body, _ := applicantC.do("POST", "/api/v1/me/trainer-application",
		fmt.Sprintf(`{"message":%q,"sample_post_id":%q}`, msg, otherPostID)); status != 400 ||
		errCode(body) != "invalid_sample_post" {
		t.Fatalf("other user's sample post: %d %v", status, body)
	}
	if status, body, _ := applicantC.do("POST", "/api/v1/me/trainer-application",
		fmt.Sprintf(`{"message":%q,"sample_post_id":"not-a-uuid"}`, msg)); status != 400 ||
		errCode(body) != "invalid_sample_post" {
		t.Fatalf("malformed sample post: %d %v", status, body)
	}

	// Apply with own sample post: 201 pending, profile pending, admins notified.
	status, body, _ = applicantC.do("POST", "/api/v1/me/trainer-application",
		fmt.Sprintf(`{"message":%q,"sample_post_id":%q}`, msg, ownPostID))
	if status != 201 {
		t.Fatalf("apply: %d %v", status, body)
	}
	application := body["application"].(map[string]any)
	applicationID, _ := application["id"].(string)
	if applicationID == "" || application["status"] != "pending" ||
		application["sample_post_id"] != ownPostID {
		t.Fatalf("application = %v", application)
	}
	var trainerStatus string
	if err := pool.QueryRow(ctx,
		`select trainer_status from profiles where user_id = $1::uuid`,
		applicantID).Scan(&trainerStatus); err != nil {
		t.Fatal(err)
	}
	if trainerStatus != "pending" {
		t.Fatalf("trainer_status=%q want pending", trainerStatus)
	}
	var adminNotifs int
	if err := pool.QueryRow(ctx, `
		select count(*) from notifications
		where user_id = $1::uuid and type = 'trainer_application_submitted'
		  and actor_id = $2::uuid`, adminID, applicantID).Scan(&adminNotifs); err != nil {
		t.Fatal(err)
	}
	if adminNotifs != 1 {
		t.Fatalf("admin notifications=%d want 1", adminNotifs)
	}

	// Duplicate pending: 409. GET returns the pending application.
	if status, body, _ := applicantC.do("POST", "/api/v1/me/trainer-application",
		fmt.Sprintf(`{"message":%q}`, msg)); status != 409 ||
		errCode(body) != "application_pending" {
		t.Fatalf("duplicate pending: %d %v", status, body)
	}
	status, body, _ = applicantC.do("GET", "/api/v1/me/trainer-application", "")
	if status != 200 || body["application"].(map[string]any)["id"] != applicationID {
		t.Fatalf("get pending application: %d %v", status, body)
	}

	// Admin queue shows the sample post summary.
	status, body, _ = adminC.do("GET",
		"/api/v1/admin/trainer-applications?status=pending&search="+runSuffix, "")
	found := false
	for _, item := range body["applications"].([]any) {
		row := item.(map[string]any)
		if row["id"] == applicationID {
			found = true
			if row["sample_post_id"] != ownPostID ||
				row["sample_post_title"] != "Sample post" ||
				row["sample_post_status"] != "published" {
				t.Fatalf("admin queue sample fields: %v", row)
			}
		}
	}
	if status != 200 || !found {
		t.Fatalf("admin queue: %d %v", status, body)
	}

	// Existing admin approve endpoint completes the flow.
	status, body, _ = adminC.do("POST",
		"/api/v1/admin/trainer-applications/"+applicationID+"/approve", "")
	if status != 200 || body["application"].(map[string]any)["status"] != "approved" {
		t.Fatalf("approve: %d %v", status, body)
	}
	if err := pool.QueryRow(ctx,
		`select trainer_status from profiles where user_id = $1::uuid`,
		applicantID).Scan(&trainerStatus); err != nil {
		t.Fatal(err)
	}
	if trainerStatus != "approved" {
		t.Fatalf("trainer_status=%q want approved", trainerStatus)
	}
	status, body, _ = applicantC.do("GET", "/api/v1/me/trainer-application", "")
	if status != 200 || body["application"].(map[string]any)["status"] != "approved" {
		t.Fatalf("get approved application: %d %v", status, body)
	}
	// Already a Trainer: re-applying is 409 already_trainer.
	if status, body, _ := applicantC.do("POST", "/api/v1/me/trainer-application",
		fmt.Sprintf(`{"message":%q}`, msg)); status != 409 ||
		errCode(body) != "already_trainer" {
		t.Fatalf("re-apply as trainer: %d %v", status, body)
	}
}
