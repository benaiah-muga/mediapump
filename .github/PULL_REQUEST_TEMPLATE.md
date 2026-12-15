## Summary

<!-- What changed and why? Link the issue if there is one. -->

## Type of change

- [ ] Bug fix
- [ ] New feature
- [ ] Enhancement
- [ ] Documentation / repository metadata
- [ ] Dependency / toolchain update
- [ ] Security hardening or fix

## Screenshots / recordings

<!-- For visible UI changes. Use generated/local fixtures, not personal libraries. -->

## Testing

<!-- Commands run and what you observed. Note any gate you could not run locally. -->

- [ ] `go vet ./...`
- [ ] `go test ./...`
- [ ] `cd web && pnpm typecheck && pnpm test && pnpm lint && pnpm build`
- [ ] Relevant release gate(s) (`node scripts/gates/...`)

## Checklist

- [ ] I read the contributing guide and code of conduct.
- [ ] I added or updated tests for behavior changes.
- [ ] I updated docs and `CHANGELOG.md` when behavior or setup changed.
- [ ] I did not include real tokens, cookies, secrets, private paths, or personal media.
- [ ] I did not add protection-evasion behavior or weaken the local security model.
- [ ] I rebuilt the PWA before the daemon binary when UI/assets changed.
- [ ] I considered accessibility, keyboard navigation, and phone-width layout for UI changes.
