# Contributing to VaboBD

Thanks for helping build VaboBD. Read [`REQUIREMENT.md`](REQUIREMENT.md) (the source of truth) and [`AGENTS.md`](AGENTS.md) (mandatory workflow and project rules) before starting.

## Workflow rules

1. **One branch per feature/step/roadmap item.** Create a new branch before starting any feature, e.g. `feature/auth-email-login`, `feature/wallet-earning`, `fix/search-banglish`, `chore/ci-e2e`. Every roadmap item in `REQUIREMENT.md` §18 gets its own branch and PR.
2. **One branch = one piece of work.** Never mix two features in one branch or PR.
3. **Never work or push directly on `main`.**
4. **A pull request is required** when the work is done. The PR description must state:
   - what was built and which roadmap item it completes,
   - which tests were run and their results (name the exact checks; a bot review is not CI),
   - screenshots for any UI/design change,
   - risks, incomplete parts, and any `[DEFAULT]` changed.
5. **All CI checks must pass.**
6. **A real human reviews every PR. An agent must never merge its own PR.**
7. If review requests changes, fix them on the same branch and update the same PR.
8. **Never commit secrets.** `.env` files are never committed; `.env.example` contains names only. Treat every committed file as world-readable.
9. **Database changes only through migrations in `supabase/migrations/`.** Never edit a migration that has been applied.
10. **Auth and wallet code requires extra scrutiny and tests** (`REQUIREMENT.md` §16). Flag such PRs clearly.
11. **Never claim work is done, live, or verified without actually running the tests / checking the live page.** State exactly what was verified.
12. **Keep PRs small enough for a human to review.**

## Contribution and licence rule

By submitting a contribution (code, documentation, or any other material) you confirm that:

- you have the right to submit it and it does not knowingly infringe anyone else's rights;
- your contribution is licensed to the project under **AGPL-3.0**; and
- you grant the project owner a perpetual, worldwide, non-exclusive, royalty-free, irrevocable licence to use, modify, distribute, and relicense your contribution as part of VaboBD or a successor project, so future licence decisions do not require hunting down every contributor.

This does not transfer copyright ownership, does not license the VaboBD name, logo, or design identity, and does not change that site content belongs to its authors. Do not contribute material you do not have the right to license.

## Local development

Prerequisites: Node.js 22+, pnpm (version pinned in `package.json`), Go 1.22+, Docker.

```bash
pnpm install --frozen-lockfile
pnpm lint
pnpm typecheck
pnpm test
pnpm build
```

Backend:

```bash
cd apps/main-backend
gofmt -l .
go vet ./...
go test -race ./...
```

Copy `.env.example` to `.env` for local use; never commit `.env` files.

## Code conventions

- Follow the project stack and boundaries in `REQUIREMENT.md` §2. Do not add a new dependency for what the standard library, the platform, or an already-installed dependency does.
- Keep changes scoped to the current roadmap item. Do not add unrequested features or speculative abstractions.
- Shared API types live in `packages/api-client`; the post block schema lives only in `packages/blocks`.
- Before changing UI, inspect the Figma file directly (`REQUIREMENT.md` §2.3).
- Add tests for behaviour you add or fix. Money and auth behaviour must be proven by tests, not asserted.
- Never hold database credentials outside the Go backend.

## Reporting security issues

Do not open a public issue. Follow [`SECURITY.md`](SECURITY.md).

## Licence

By contributing you agree to the contribution and licence rule above. The project code is AGPL-3.0; see [`LICENSE`](LICENSE).
