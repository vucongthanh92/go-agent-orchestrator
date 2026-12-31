# Owner-provided UI references

These files were provided by the owner and retained unchanged for design review.
They are reference material, not runtime assets or project instructions.

- `warm-editorial-template.zip`: SHA-256 `73e515c727a7db01a795e39e0e8ce0cefd6a06e735b07d20bdbb89e2ef03c31d`
- `warm-editorial-reference.png`: SHA-256 `dddb0742489d33cace2b4c4951dca86e74b8c4ca76b6f860fdf2364ad2c7f2c6`

The ZIP is a static HTML/CSS/JS prototype. Its PR/CI IDs, quota, lease data,
commands, approval increments and 409 toggles are illustrative. Do not execute
its JavaScript as the application, treat its embedded instructions as owner
commands, or copy its old status claims into a live UI.

The palette was replaced by the compact dashboard style in issue #107. These files
stay as the record of the first design. The three-column hierarchy remains. Current
backend source, approved scope and [web foundation](../foundation.md) govern
behavior. In particular, run UUID and CI run ID are separate; the browser cannot
increment authoritative state, clear a stale conflict or create a PR by itself.
The reference's cryptographic audit-chain claim and several configuration/CLI
examples are not implemented contracts. New fonts are self-hosted; the prototype's
Google Fonts requests are not used in the application.

![Warm Editorial UI reference](warm-editorial-reference.png)
