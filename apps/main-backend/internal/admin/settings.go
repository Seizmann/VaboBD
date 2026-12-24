package admin

import (
	"bytes"
	"encoding/json"
	"errors"
	"math"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gofiber/fiber/v3"
	"github.com/jackc/pgx/v5"

	"github.com/Seizmann/VaboBD/apps/main-backend/internal/auth"
)

// Settings are seeded rows with typed JSON values (numbers are JSON
// numbers, flags are booleans — migration 20261223000004). PATCH validates
// the new value against the existing value's JSON type so a limit can
// never silently become a string the readers would fall back on. New keys
// cannot be created through the API; they arrive via migrations.

type setting struct {
	Key         string          `json:"key"`
	Value       json.RawMessage `json:"value"`
	Description string          `json:"description"`
	UpdatedBy   *string         `json:"updated_by"`
	CreatedAt   time.Time       `json:"created_at"`
	UpdatedAt   time.Time       `json:"updated_at"`
}

func (s *Service) listSettings(c fiber.Ctx) error {
	rows, err := s.pool.Query(c.Context(), `
		select key, value, description, updated_by::text, created_at, updated_at
		from settings order by key asc`)
	if err != nil {
		return internalErr(c)
	}
	defer rows.Close()
	items := []setting{}
	for rows.Next() {
		var v setting
		if err := rows.Scan(&v.Key, &v.Value, &v.Description, &v.UpdatedBy,
			&v.CreatedAt, &v.UpdatedAt); err != nil {
			return internalErr(c)
		}
		items = append(items, v)
	}
	if rows.Err() != nil {
		return internalErr(c)
	}
	return c.JSON(fiber.Map{"settings": items})
}

// jsonTypeName names a decoded JSON value's type for validation messages.
func jsonTypeName(v any) string {
	switch v.(type) {
	case nil:
		return "null"
	case bool:
		return "boolean"
	case json.Number:
		return "number"
	case string:
		return "string"
	case []any:
		return "array"
	case map[string]any:
		return "object"
	default:
		return "unknown"
	}
}

func decodeJSONValue(raw json.RawMessage) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	if dec.More() {
		return nil, errors.New("trailing data")
	}
	return v, nil
}

// validateSettingValue checks next against existing's JSON type. Numbers:
// an integral existing value (all seeded numeric settings) requires an
// integral, non-negative next value — limits/rates/thresholds below zero
// are meaningless and would break readers. Returns the expected type name
// for the error message; err is nil when valid.
func validateSettingValue(existing, next json.RawMessage) (string, error) {
	if len(next) > 8192 {
		return "", errors.New("value is too large")
	}
	oldVal, err := decodeJSONValue(existing)
	if err != nil {
		return "", errors.New("stored value is invalid")
	}
	newVal, err := decodeJSONValue(next)
	if err != nil {
		return jsonTypeName(oldVal), errors.New("value is not valid JSON")
	}
	expected := jsonTypeName(oldVal)
	if jsonTypeName(newVal) != expected {
		return expected, errors.New("type mismatch")
	}
	switch old := oldVal.(type) {
	case json.Number:
		oldFloat, err := old.Float64()
		if err != nil {
			return expected, errors.New("stored value is invalid")
		}
		newFloat, err := newVal.(json.Number).Float64()
		if err != nil || math.IsNaN(newFloat) || math.IsInf(newFloat, 0) {
			return expected, errors.New("value is not a finite number")
		}
		if oldFloat == math.Trunc(oldFloat) && newFloat != math.Trunc(newFloat) {
			return expected, errors.New("value must be a whole number")
		}
		if newFloat < 0 {
			return expected, errors.New("value must not be negative")
		}
		if newFloat > 1e12 {
			return expected, errors.New("value is too large")
		}
	case string:
		if utf8.RuneCountInString(newVal.(string)) > 2000 {
			return expected, errors.New("value is too long")
		}
	}
	return expected, nil
}

func (s *Service) patchSetting(c fiber.Ctx) error {
	actor := auth.PrincipalFrom(c)
	key := c.Params("key")
	var in struct {
		Value json.RawMessage `json:"value"`
	}
	if !bindJSON(c, &in) || in.Value == nil {
		return writeErr(c, fiber.StatusBadRequest, "invalid_input",
			`Body must be {"value": ...}`)
	}
	ctx := c.Context()
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return internalErr(c)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var current setting
	err = tx.QueryRow(ctx, `
		select key, value, description, updated_by::text, created_at, updated_at
		from settings where key = $1 for update`, key).
		Scan(&current.Key, &current.Value, &current.Description, &current.UpdatedBy,
			&current.CreatedAt, &current.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return notFound(c)
	}
	if err != nil {
		return internalErr(c)
	}
	if expected, verr := validateSettingValue(current.Value, in.Value); verr != nil {
		message := "Invalid value for setting " + key + ": " + verr.Error()
		if expected != "" {
			message += " (expected a JSON " + expected + ")"
		}
		return writeErr(c, fiber.StatusBadRequest, "invalid_setting_value", message)
	}
	// Store the canonical re-marshal so formatting cannot smuggle anything.
	decoded, err := decodeJSONValue(in.Value)
	if err != nil {
		return writeErr(c, fiber.StatusBadRequest, "invalid_setting_value", "Invalid value")
	}
	canonical, err := json.Marshal(decoded)
	if err != nil {
		return internalErr(c)
	}
	var updated setting
	err = tx.QueryRow(ctx, `
		update settings set value = $2::jsonb, updated_by = $3::uuid, updated_at = now()
		where key = $1
		returning key, value, description, updated_by::text, created_at, updated_at`,
		key, string(canonical), actor.ID).
		Scan(&updated.Key, &updated.Value, &updated.Description, &updated.UpdatedBy,
			&updated.CreatedAt, &updated.UpdatedAt)
	if err != nil {
		return internalErr(c)
	}
	var oldDecoded any
	_ = json.Unmarshal(current.Value, &oldDecoded)
	if err := auditTx(ctx, tx, actor.ID, "setting.updated", "setting", key,
		map[string]any{"from": oldDecoded, "to": decoded}); err != nil {
		return internalErr(c)
	}
	if err := tx.Commit(ctx); err != nil {
		return internalErr(c)
	}
	return c.JSON(fiber.Map{"setting": updated})
}

// --- audit log (admin only) ---

type auditEntry struct {
	ID            string          `json:"id"`
	ActorID       *string         `json:"actor_id"`
	ActorUsername *string         `json:"actor_username"`
	Action        string          `json:"action"`
	EntityType    string          `json:"entity_type"`
	EntityID      *string         `json:"entity_id"`
	Metadata      json.RawMessage `json:"metadata"`
	CreatedAt     time.Time       `json:"created_at"`
}

func (s *Service) listAuditLog(c fiber.Ctx) error {
	limit, cur, ok := pageParams(c)
	if !ok {
		return nil
	}
	q := &queryBuilder{}
	if action := strings.TrimSpace(c.Query("action")); action != "" {
		if utf8.RuneCountInString(action) > 100 {
			return writeErr(c, fiber.StatusBadRequest, "invalid_input", "action filter is too long")
		}
		q.add("a.action = ?", action)
	}
	if entityType := strings.TrimSpace(c.Query("entity_type")); entityType != "" {
		if utf8.RuneCountInString(entityType) > 100 {
			return writeErr(c, fiber.StatusBadRequest, "invalid_input", "entity_type filter is too long")
		}
		q.add("a.entity_type = ?", entityType)
	}
	if actorID := c.Query("actor_id"); actorID != "" {
		if !validUUID(actorID) {
			return writeErr(c, fiber.StatusBadRequest, "invalid_input", "actor_id must be a UUID")
		}
		q.add("a.actor_id = ?::uuid", actorID)
	}
	q.addCursor("a.created_at", "a.id", cur)
	rows, err := s.pool.Query(c.Context(), `
		select a.id::text, a.actor_id::text, p.username, a.action,
		  a.entity_type, a.entity_id, a.metadata, a.created_at
		from audit_log a
		left join profiles p on p.user_id = a.actor_id `+
		q.whereClause()+`order by a.created_at desc, a.id desc`+q.limitArg(limit), q.args...)
	if err != nil {
		return internalErr(c)
	}
	defer rows.Close()
	items := []auditEntry{}
	for rows.Next() {
		var v auditEntry
		if err := rows.Scan(&v.ID, &v.ActorID, &v.ActorUsername, &v.Action,
			&v.EntityType, &v.EntityID, &v.Metadata, &v.CreatedAt); err != nil {
			return internalErr(c)
		}
		items = append(items, v)
	}
	if rows.Err() != nil {
		return internalErr(c)
	}
	next := ""
	if len(items) > limit {
		last := items[limit-1]
		items = items[:limit]
		next = encodeCursor(cursor{Nano: last.CreatedAt.UnixNano(), ID: last.ID})
	}
	return c.JSON(fiber.Map{"entries": items, "next_cursor": next})
}

// --- email outbox (admin only, read-only, payload redacted) ---

var outboxStatuses = map[string]bool{
	"queued": true, "sending": true, "sent": true, "failed": true,
}

type outboxEntry struct {
	ID                string          `json:"id"`
	ToEmail           string          `json:"to_email"`
	Template          string          `json:"template"`
	Payload           json.RawMessage `json:"payload"`
	Status            string          `json:"status"`
	Attempts          int             `json:"attempts"`
	NextAttemptAt     time.Time       `json:"next_attempt_at"`
	LastError         *string         `json:"last_error"`
	ProviderMessageID *string         `json:"provider_message_id"`
	SentAt            *time.Time      `json:"sent_at"`
	CreatedAt         time.Time       `json:"created_at"`
	UpdatedAt         time.Time       `json:"updated_at"`
}

// sensitivePayloadKey reports whether a payload key names a credential or
// a link carrying one. Auth email payloads are {token, link} — the raw
// token must never leave through this endpoint.
func sensitivePayloadKey(key string) bool {
	k := strings.ToLower(key)
	if k == "code" {
		return true
	}
	for _, part := range []string{
		"token", "link", "url", "secret", "password", "passwd", "otp", "href", "redirect",
	} {
		if strings.Contains(k, part) {
			return true
		}
	}
	return false
}

func redactValue(v any) any {
	switch value := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(value))
		for k, item := range value {
			if sensitivePayloadKey(k) {
				out[k] = "[redacted]"
			} else {
				out[k] = redactValue(item)
			}
		}
		return out
	case []any:
		out := make([]any, len(value))
		for i, item := range value {
			out[i] = redactValue(item)
		}
		return out
	case string:
		// A token smuggled inside an innocently-named string value.
		lower := strings.ToLower(value)
		if strings.Contains(lower, "token=") || strings.Contains(lower, "token%3d") {
			return "[redacted]"
		}
		return value
	default:
		return v
	}
}

// redactPayload returns the payload with credential/link fields replaced.
// Unparseable payloads are fully redacted rather than passed through.
func redactPayload(raw []byte) json.RawMessage {
	var decoded any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		return json.RawMessage(`"[redacted]"`)
	}
	out, err := json.Marshal(redactValue(decoded))
	if err != nil {
		return json.RawMessage(`"[redacted]"`)
	}
	return out
}

func (s *Service) listEmailOutbox(c fiber.Ctx) error {
	limit, cur, ok := pageParams(c)
	if !ok {
		return nil
	}
	q := &queryBuilder{}
	if status := c.Query("status"); status != "" {
		if !outboxStatuses[status] {
			return writeErr(c, fiber.StatusBadRequest, "invalid_status",
				"status must be queued, sending, sent, or failed")
		}
		q.add("status = ?", status)
	}
	if search := strings.TrimSpace(c.Query("search")); search != "" {
		if utf8.RuneCountInString(search) > 200 {
			return writeErr(c, fiber.StatusBadRequest, "invalid_input", "Search is too long")
		}
		q.args = append(q.args, likePattern(search))
		n := "$" + strconv.Itoa(len(q.args))
		q.where = append(q.where, `(to_email ilike `+n+` escape '\'
			or template ilike `+n+` escape '\')`)
	}
	q.addCursor("created_at", "id", cur)
	rows, err := s.pool.Query(c.Context(), `
		select id::text, to_email, template, payload, status, attempts,
		  next_attempt_at, last_error, provider_message_id, sent_at,
		  created_at, updated_at
		from email_outbox `+
		q.whereClause()+`order by created_at desc, id desc`+q.limitArg(limit), q.args...)
	if err != nil {
		return internalErr(c)
	}
	defer rows.Close()
	items := []outboxEntry{}
	for rows.Next() {
		var v outboxEntry
		var payload []byte
		if err := rows.Scan(&v.ID, &v.ToEmail, &v.Template, &payload, &v.Status,
			&v.Attempts, &v.NextAttemptAt, &v.LastError, &v.ProviderMessageID,
			&v.SentAt, &v.CreatedAt, &v.UpdatedAt); err != nil {
			return internalErr(c)
		}
		v.Payload = redactPayload(payload)
		items = append(items, v)
	}
	if rows.Err() != nil {
		return internalErr(c)
	}
	next := ""
	if len(items) > limit {
		last := items[limit-1]
		items = items[:limit]
		next = encodeCursor(cursor{Nano: last.CreatedAt.UnixNano(), ID: last.ID})
	}
	return c.JSON(fiber.Map{"emails": items, "next_cursor": next})
}
