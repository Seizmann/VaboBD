## What changed

<!-- What was built, and which roadmap item (REQUIREMENT.md §18) does this complete? -->

## Tests run and results

<!-- Name the exact commands/checks and their results. A bot review is not CI. -->

- [ ] `pnpm lint` —
- [ ] `pnpm typecheck` —
- [ ] `pnpm test` —
- [ ] `pnpm build` —
- [ ] Backend checks (`gofmt`, `go vet`, `golangci-lint`, `go test -race`) —
- [ ] CI checks all pass

## Screenshots

<!-- Required for any UI/design change. Link or attach before/after screenshots. -->

## Risks, incomplete parts, and [DEFAULT] changes

<!-- List risks, anything left incomplete, and any [DEFAULT] from REQUIREMENT.md that changed. -->

## Checklist

- [ ] One branch, one piece of work; not pushed directly to `main`
- [ ] No secrets committed (`.env` files excluded; `.env.example` names only)
- [ ] Database changes are migrations in `supabase/migrations/`; no applied migration was edited
- [ ] Auth or wallet code? Flag it here for extra scrutiny and tests:
- [ ] `REQUIREMENT.md` updated if the owner's instruction conflicted with it
- [ ] Ready for human review — an agent must not merge this PR
