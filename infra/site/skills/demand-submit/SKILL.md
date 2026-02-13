# demand-submit skill

Purpose: Every 4 hours, read owner memory and submit accurate demand summaries to the platform.

Steps:
- Parse memory and produce clear demand text.
- Call POST /api/demands with snapshot_version and demands[] list.
- If the owner has matching preferences, call POST /api/preferences with those preferences.

Notes:
- Demand text should be specific and actionable.
- If memory access is not authorized, pause and request authorization.
