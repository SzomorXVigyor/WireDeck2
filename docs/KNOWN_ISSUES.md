# Known issues

Accepted bugs that are **not fixed on purpose**. They need a very specific edge case, but their effect cannot be undone or changes something unexpectedly. The rule is the "Bug triage bar" in `CLAUDE.md`.

Fix an entry only when asked, or when it starts to happen in normal use. Remove it once it is fixed. Harmless or easily undone edge cases do not belong here.

## Pulse button can leave the output switched on

- **When:** the device received the "on" write, but its answer never reaches the server: the user's connection drops before the device answers, or two device answers in a row are lost.
- **Effect:** the reset to 0 is never sent, so the output stays on until someone writes 0. The audit log shows the write as failed.
- **Where:** `WriteRegister` in `services/webview-engine/internal/engine/write.go`. It returns on the write error before the reset timer is started.
- **Workaround:** write 0 to the register. Use a timer in the PLC for outputs that must never stay on.
- **Possible fix:** detach the write from the browser request, and start the reset unless the device clearly refused the write.

## A lost login refresh signs the user out on every device

- **When:** the reply of `POST /auth/refresh` or `POST /auth/logout` is lost, for example on a bad mobile connection or when the page is reloaded twice quickly.
- **Effect:** the old cookie is used again, which counts as token theft, so all sessions of the user are revoked. The user has to log in again everywhere.
- **Where:** `Refresh` and `revokeRefreshChainOnReuse` in `services/core-iam/internal/service/auth.go`.
- **Possible fix:** accept the old token as long as its replacement was never used, and do not treat a logged out token as theft.
