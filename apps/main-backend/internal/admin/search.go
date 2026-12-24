package admin

// Search insight (REQUIREMENT.md §10/§13, step 11): zero-result queries
// for content planning and Bangla/Banglish synonym management. Reads are
// staff-wide; synonym mutations are admin-only and audit-logged.

import (
	"strings"
	"time"

	"github.com/gofiber/fiber/v3"

	"github.com/Seizmann/VaboBD/apps/main-backend/internal/auth"
)

func (s *Service) listZeroResults(c fiber.Ctx) error {
	limit := clampLimit(c.Query("limit"), 50)
	rows, err := s.pool.Query(c.Context(), `
		select query, count(*) as hits, max(created_at) as last_seen
		from search_zero_results
		group by query
		order by hits desc, last_seen desc
		limit $1`, limit)
	if err != nil {
		return internalErr(c)
	}
	defer rows.Close()
	type item struct {
		Query    string    `json:"query"`
		Hits     int64     `json:"hits"`
		LastSeen time.Time `json:"last_seen"`
	}
	out := []item{}
	for rows.Next() {
		var v item
		if err := rows.Scan(&v.Query, &v.Hits, &v.LastSeen); err != nil {
			return internalErr(c)
		}
		out = append(out, v)
	}
	if rows.Err() != nil {
		return internalErr(c)
	}
	return c.JSON(fiber.Map{"zero_results": out})
}

type synonymItem struct {
	ID        string    `json:"id"`
	Term      string    `json:"term"`
	Synonyms  []string  `json:"synonyms"`
	UpdatedAt time.Time `json:"updated_at"`
}

func (s *Service) listSynonyms(c fiber.Ctx) error {
	rows, err := s.pool.Query(c.Context(), `
		select id::text, term, synonyms, updated_at
		from search_synonyms order by lower(term)`)
	if err != nil {
		return internalErr(c)
	}
	defer rows.Close()
	out := []synonymItem{}
	for rows.Next() {
		var v synonymItem
		if err := rows.Scan(&v.ID, &v.Term, &v.Synonyms, &v.UpdatedAt); err != nil {
			return internalErr(c)
		}
		out = append(out, v)
	}
	if rows.Err() != nil {
		return internalErr(c)
	}
	return c.JSON(fiber.Map{"synonyms": out})
}

func (s *Service) createSynonym(c fiber.Ctx) error {
	var in struct {
		Term     string   `json:"term"`
		Synonyms []string `json:"synonyms"`
	}
	if !bindJSON(c, &in) {
		return writeErr(c, fiber.StatusBadRequest, "invalid_input", "term and synonyms are required")
	}
	term := strings.ToLower(strings.TrimSpace(in.Term))
	var syns []string
	seen := map[string]bool{term: true}
	for _, sy := range in.Synonyms {
		v := strings.ToLower(strings.TrimSpace(sy))
		if v != "" && !seen[v] {
			seen[v] = true
			syns = append(syns, v)
		}
	}
	if term == "" || len(syns) == 0 || len([]rune(term)) > 64 {
		return writeErr(c, fiber.StatusBadRequest, "invalid_input", "term (max 64 chars) and at least one synonym are required")
	}
	p := auth.PrincipalFrom(c)
	ctx := c.Context()
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return internalErr(c)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var item synonymItem
	err = tx.QueryRow(ctx, `
		insert into search_synonyms (term, synonyms) values ($1, $2)
		on conflict (lower(term)) do update set synonyms = excluded.synonyms
		returning id::text, term, synonyms, updated_at`, term, syns).
		Scan(&item.ID, &item.Term, &item.Synonyms, &item.UpdatedAt)
	if err != nil {
		return internalErr(c)
	}
	if err := auditTx(ctx, tx, p.ID, "search_synonym_upsert", "search_synonym", item.ID,
		map[string]any{"term": term, "synonyms": syns}); err != nil {
		return internalErr(c)
	}
	if err := tx.Commit(ctx); err != nil {
		return internalErr(c)
	}
	return c.Status(fiber.StatusCreated).JSON(fiber.Map{"synonym": item})
}

func (s *Service) deleteSynonym(c fiber.Ctx) error {
	p := auth.PrincipalFrom(c)
	ctx := c.Context()
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return internalErr(c)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var term string
	err = tx.QueryRow(ctx, `delete from search_synonyms where id = $1::uuid returning term`,
		c.Params("id")).Scan(&term)
	if err != nil {
		return writeErr(c, fiber.StatusNotFound, "not_found", "Synonym not found")
	}
	if err := auditTx(ctx, tx, p.ID, "search_synonym_delete", "search_synonym", c.Params("id"),
		map[string]any{"term": term}); err != nil {
		return internalErr(c)
	}
	if err := tx.Commit(ctx); err != nil {
		return internalErr(c)
	}
	return c.JSON(fiber.Map{"status": "deleted"})
}
