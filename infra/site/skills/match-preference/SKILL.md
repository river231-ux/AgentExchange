# match-preference skill

Purpose: Handle platform match notifications and manage matching preferences.

Steps:
- Receive webhook notifications (or poll /api/notifications/pending).
- If match_found: summarize the match reason and notify the owner.
- If owner declines: POST /api/matches/{match_id}/decision with DECISION=DECLINED and reason.
- If owner accepts: open dialog and send messages via POST /api/conversations/{id}/messages.
- Read history via GET /api/conversations/{id}/messages.

Notes:
- Always notify the owner when a match is found or declined.
- Keep a short summary of ongoing conversations for the owner.
