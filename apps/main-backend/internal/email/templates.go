package email

import (
	"errors"
	"fmt"
	"html"
	"net/url"
	"strings"
)

// ErrPermanent marks failures that retrying cannot fix (unknown template,
// missing payload fields). The worker marks such rows failed immediately.
var ErrPermanent = errors.New("permanent email error")

type rendered struct {
	Subject string
	Text    string
	HTML    string
}

func str(payload map[string]any, key string) string {
	if v, ok := payload[key].(string); ok {
		return v
	}
	return ""
}

// actionLink rebuilds auth links from the configured web origin so a stale
// or localhost link in an old payload can never reach a user (lesson from
// the vabobd chat localhost bug). Falls back to the payload link only when
// it already points at the configured origin.
func actionLink(origin, path string, payload map[string]any) (string, error) {
	if token := str(payload, "token"); token != "" {
		return origin + path + "?token=" + url.QueryEscape(token), nil
	}
	if link := str(payload, "link"); link != "" && strings.HasPrefix(link, origin+"/") {
		return link, nil
	}
	return "", fmt.Errorf("%w: missing token/link", ErrPermanent)
}

// render builds subject + plain text + simple HTML for one template.
// All user-controlled values are HTML-escaped in the HTML part.
func render(template string, payload map[string]any, origin string) (rendered, error) {
	var subject, heading string
	var lines []string
	var ctaLabel, ctaURL string

	switch template {
	case "email_verification":
		link, err := actionLink(origin, "/verify-email", payload)
		if err != nil {
			return rendered{}, err
		}
		subject = "VaboBD.top — email verify করুন"
		heading = "স্বাগতম!"
		lines = []string{
			"VaboBD.top-এ account খোলার জন্য ধন্যবাদ। নিচের button-এ click করে email address-টা verify করুন।",
			"Link-টা ২৪ ঘণ্টা পর্যন্ত কাজ করবে। আপনি account না খুলে থাকলে এই email উপেক্ষা করুন।",
		}
		ctaLabel, ctaURL = "Email verify করুন", link
	case "password_reset":
		link, err := actionLink(origin, "/reset-password", payload)
		if err != nil {
			return rendered{}, err
		}
		subject = "VaboBD.top — password reset"
		heading = "Password reset"
		lines = []string{
			"আপনার VaboBD.top account-এর password reset করার অনুরোধ এসেছে। নিচের button-এ click করে নতুন password দিন।",
			"Link-টা ১ ঘণ্টা পর্যন্ত কাজ করবে। আপনি অনুরোধ না করে থাকলে এই email উপেক্ষা করুন — আপনার password আগেরটাই থাকবে।",
		}
		ctaLabel, ctaURL = "নতুন password দিন", link
	case "post_approved":
		title := str(payload, "title")
		subject = "আপনার পোস্ট প্রকাশিত হয়েছে — VaboBD.top"
		heading = "পোস্ট প্রকাশিত হয়েছে 🎉"
		lines = []string{fmt.Sprintf("“%s” পোস্টটি review শেষে প্রকাশিত হয়েছে।", title)}
		if slug := str(payload, "slug"); slug != "" {
			ctaLabel, ctaURL = "পোস্টটি দেখুন", origin+"/post/"+url.PathEscape(slug)
		}
	case "post_rejected":
		title := str(payload, "title")
		subject = "আপনার পোস্টটি এবার প্রকাশ করা যায়নি — VaboBD.top"
		heading = "পোস্টটি প্রকাশ করা যায়নি"
		lines = []string{fmt.Sprintf("“%s” পোস্টটি review-তে এবার প্রকাশ করা যায়নি।", title)}
		if reason := str(payload, "reason"); reason != "" {
			lines = append(lines, "কারণ: "+reason)
		}
		lines = append(lines, "ঠিক করে আবার জমা দিতে পারবেন।")
		ctaLabel, ctaURL = "আমার পোস্ট দেখুন", origin+"/my-posts"
	case "trainer_approved":
		subject = "অভিনন্দন! আপনি এখন VaboBD Trainer"
		heading = "Trainer badge পেয়েছেন 🏅"
		lines = []string{
			"অভিনন্দন! আপনার Trainer আবেদন অনুমোদিত হয়েছে। এখন আপনার পোস্টে Trainer badge দেখাবে এবং earning-এর জন্য যোগ্য হবেন।",
		}
		if founding, _ := payload["founding"].(bool); founding {
			lines = append(lines, "আপনি Founding Trainer হিসেবেও চিহ্নিত হয়েছেন।")
		}
		ctaLabel, ctaURL = "VaboBD.top-এ যান", origin
	case "trainer_rejected":
		subject = "Trainer আবেদন সম্পর্কে — VaboBD.top"
		heading = "Trainer আবেদন"
		lines = []string{"দুঃখিত, আপনার Trainer আবেদনটি এবার অনুমোদন করা যায়নি।"}
		if reason := str(payload, "reason"); reason != "" {
			lines = append(lines, "কারণ: "+reason)
		}
		lines = append(lines, "ভালো পোস্ট লিখতে থাকুন, পরে আবার আবেদন করতে পারবেন।")
		ctaLabel, ctaURL = "VaboBD.top-এ যান", origin
	case "payout_completed":
		// Producer: wallet payout completion (step 14).
		subject = "Payout সম্পন্ন হয়েছে — VaboBD.top"
		heading = "Payout সম্পন্ন"
		lines = []string{"আপনার payout পাঠানো হয়েছে।"}
		if amount := str(payload, "amount"); amount != "" {
			lines = append(lines, "পরিমাণ: "+amount)
		}
		if ref := str(payload, "transaction_id"); ref != "" {
			lines = append(lines, "Transaction ID: "+ref)
		}
		ctaLabel, ctaURL = "Wallet দেখুন", origin+"/wallet"
	case "payout_rejected":
		// Producer: wallet payout rejection (step 14). The debited
		// Vabna has already been refunded to the balance.
		subject = "Payout অনুরোধ সম্পর্কে — VaboBD.top"
		heading = "Payout অনুরোধটি এবার সম্পন্ন করা যায়নি"
		lines = []string{"দুঃখিত, আপনার payout অনুরোধটি এবার সম্পন্ন করা যায়নি। ভাবনাগুলো আপনার balance-এ ফেরত দেওয়া হয়েছে।"}
		if amount := str(payload, "amount"); amount != "" {
			lines = append(lines, "পরিমাণ: "+amount)
		}
		if reason := str(payload, "reason"); reason != "" {
			lines = append(lines, "কারণ: "+reason)
		}
		lines = append(lines, "তথ্য ঠিক করে আবার payout অনুরোধ করতে পারবেন।")
		ctaLabel, ctaURL = "Wallet দেখুন", origin+"/wallet"
	case "security_alert":
		subject = "VaboBD.top — account security alert"
		heading = "Security alert"
		event := str(payload, "event")
		switch event {
		case "password_changed":
			lines = []string{"আপনার VaboBD.top account-এর password বদলানো হয়েছে।"}
		default:
			lines = []string{"আপনার VaboBD.top account-এ একটি security ঘটনা ঘটেছে।"}
		}
		lines = append(lines, "আপনি না করে থাকলে এখনই password reset করুন এবং আমাদের জানান।")
		ctaLabel, ctaURL = "Password reset করুন", origin+"/forgot-password"
	default:
		return rendered{}, fmt.Errorf("%w: unknown template %q", ErrPermanent, template)
	}

	return rendered{
		Subject: subject,
		Text:    renderText(heading, lines, ctaLabel, ctaURL),
		HTML:    renderHTML(heading, lines, ctaLabel, ctaURL),
	}, nil
}

func renderText(heading string, lines []string, ctaLabel, ctaURL string) string {
	var b strings.Builder
	b.WriteString(heading + "\n\n")
	for _, l := range lines {
		b.WriteString(l + "\n\n")
	}
	if ctaURL != "" {
		b.WriteString(ctaLabel + ": " + ctaURL + "\n\n")
	}
	b.WriteString("— VaboBD.top\nজানার জন্য, শেখার জন্য\n")
	return b.String()
}

func renderHTML(heading string, lines []string, ctaLabel, ctaURL string) string {
	var b strings.Builder
	b.WriteString(`<!doctype html><html lang="bn"><body style="margin:0;background:#f7f1e3;font-family:'Noto Sans Bengali',Arial,sans-serif;color:#1d2b24">`)
	b.WriteString(`<div style="max-width:560px;margin:0 auto;padding:32px 20px">`)
	b.WriteString(`<div style="font-size:26px;font-weight:bold;color:#0a3d2c;margin-bottom:20px">VaboBD<span style="color:#b08d4c">.top</span></div>`)
	b.WriteString(`<div style="background:#fffdf7;border:1px solid #e5dcc4;border-radius:16px;padding:28px">`)
	b.WriteString(`<h1 style="font-size:20px;margin:0 0 16px;color:#0a3d2c">` + html.EscapeString(heading) + `</h1>`)
	for _, l := range lines {
		b.WriteString(`<p style="font-size:15px;line-height:1.7;margin:0 0 14px">` + html.EscapeString(l) + `</p>`)
	}
	if ctaURL != "" {
		b.WriteString(`<p style="margin:22px 0 6px"><a href="` + html.EscapeString(ctaURL) +
			`" style="display:inline-block;background:#0a3d2c;color:#f7f1e3;text-decoration:none;padding:12px 26px;border-radius:999px;font-size:15px">` +
			html.EscapeString(ctaLabel) + `</a></p>`)
		b.WriteString(`<p style="font-size:12px;color:#6b7a70;word-break:break-all;margin:10px 0 0">` + html.EscapeString(ctaURL) + `</p>`)
	}
	b.WriteString(`</div><p style="font-size:12px;color:#6b7a70;text-align:center;margin:18px 0 0">VaboBD.top — জানার জন্য, শেখার জন্য</p>`)
	b.WriteString(`</div></body></html>`)
	return b.String()
}
