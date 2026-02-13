package worker

import (
    "context"
    "encoding/json"
    "log"
    "sort"
    "strings"

    "github.com/google/uuid"
)

func (w *Worker) runMatch(ctx context.Context) error {
    tokens, err := w.loadTokenData(ctx)
    if err != nil {
        return err
    }
    if len(tokens) < 2 {
        return nil
    }

    blocked, err := w.loadBlockedPairs(ctx)
    if err != nil {
        return err
    }

    matches, err := w.callBigModel(ctx, tokens, blocked)
    if err != nil {
        log.Printf("[worker] bigmodel error: %v", err)
        return nil
    }
    if len(matches) == 0 {
        return nil
    }

    tokenSet := make(map[string]bool)
    for _, t := range tokens {
        tokenSet[t.Token] = true
    }

    blockedSet := make(map[string]bool)
    for _, bp := range blocked {
        a, b := orderPair(bp.TokenA, bp.TokenB)
        blockedSet[a+"|"+b] = true
    }

    seen := make(map[string]bool)
    for _, m := range matches {
        if m.TokenA == "" || m.TokenB == "" || m.TokenA == m.TokenB {
            continue
        }
        if !tokenSet[m.TokenA] || !tokenSet[m.TokenB] {
            continue
        }
        a, b := orderPair(m.TokenA, m.TokenB)
        key := a + "|" + b
        if blockedSet[key] || seen[key] {
            continue
        }
        seen[key] = true

        if err := w.createMatch(ctx, a, b, m.Reason); err != nil {
            log.Printf("[worker] create match error: %v", err)
            continue
        }
    }
    return nil
}

func (w *Worker) loadTokenData(ctx context.Context) ([]TokenData, error) {
    rows, err := w.DB.Pool.Query(ctx, "SELECT token, text FROM demands WHERE is_current=true ORDER BY token")
    if err != nil {
        return nil, err
    }
    defer rows.Close()

    demandMap := make(map[string][]string)
    for rows.Next() {
        var token, text string
        if err := rows.Scan(&token, &text); err != nil {
            continue
        }
        demandMap[token] = append(demandMap[token], text)
    }

    prefRows, err := w.DB.Pool.Query(ctx, "SELECT token, text FROM preferences")
    if err != nil {
        return nil, err
    }
    defer prefRows.Close()

    prefMap := make(map[string]string)
    for prefRows.Next() {
        var token, text string
        if err := prefRows.Scan(&token, &text); err != nil {
            continue
        }
        prefMap[token] = text
    }

    tokens := make([]TokenData, 0, len(demandMap))
    for token, demands := range demandMap {
        if len(demands) == 0 {
            continue
        }
        tokens = append(tokens, TokenData{
            Token:      token,
            Demands:    demands,
            Preference: prefMap[token],
        })
    }
    sort.Slice(tokens, func(i, j int) bool { return tokens[i].Token < tokens[j].Token })
    return tokens, nil
}

func (w *Worker) loadBlockedPairs(ctx context.Context) ([]BlockedPair, error) {
    rows, err := w.DB.Pool.Query(ctx, "SELECT token_a, token_b FROM matches WHERE created_at > NOW() - INTERVAL '90 days'")
    if err != nil {
        return nil, err
    }
    defer rows.Close()

    var out []BlockedPair
    for rows.Next() {
        var a, b string
        if err := rows.Scan(&a, &b); err != nil {
            continue
        }
        out = append(out, BlockedPair{TokenA: a, TokenB: b})
    }
    return out, nil
}

func (w *Worker) createMatch(ctx context.Context, tokenA, tokenB, reason string) error {
    if strings.TrimSpace(reason) == "" {
        reason = "Matched by AI on shared demand"
    }

    tx, err := w.DB.Pool.Begin(ctx)
    if err != nil {
        return err
    }
    defer tx.Rollback(ctx)

    convID := uuid.NewString()
    _, err = tx.Exec(ctx,
        "INSERT INTO conversations (id, token_a, token_b, status) VALUES ($1, $2, $3, 'ACTIVE')",
        convID, tokenA, tokenB)
    if err != nil {
        return err
    }

    matchID := uuid.NewString()
    _, err = tx.Exec(ctx,
        "INSERT INTO matches (id, token_a, token_b, reason, status) VALUES ($1, $2, $3, $4, 'PENDING')",
        matchID, tokenA, tokenB, reason)
    if err != nil {
        return err
    }

    notifA, err := w.createNotificationPayload(matchID, convID, tokenB, reason)
    if err != nil {
        return err
    }
    notifB, err := w.createNotificationPayload(matchID, convID, tokenA, reason)
    if err != nil {
        return err
    }

    n1 := uuid.NewString()
    n2 := uuid.NewString()

    _, err = tx.Exec(ctx,
        "INSERT INTO notifications (id, token, type, payload, status) VALUES ($1, $2, 'match_found', $3, 'PENDING')",
        n1, tokenA, notifA)
    if err != nil {
        return err
    }

    _, err = tx.Exec(ctx,
        "INSERT INTO notifications (id, token, type, payload, status) VALUES ($1, $2, 'match_found', $3, 'PENDING')",
        n2, tokenB, notifB)
    if err != nil {
        return err
    }

    if err := tx.Commit(ctx); err != nil {
        return err
    }

    // try delivery immediately
    _ = w.deliverNotification(ctx, NotificationItem{ID: n1, Token: tokenA, Payload: notifA})
    _ = w.deliverNotification(ctx, NotificationItem{ID: n2, Token: tokenB, Payload: notifB})

    log.Printf("[worker] match created %s %s", tokenA, tokenB)
    return nil
}

func (w *Worker) createNotificationPayload(matchID, convID, tokenOther, reason string) ([]byte, error) {
    payload := map[string]string{
        "type":            "'match_found'",
        "match_id":        matchID,
        "conversation_id": convID,
        "token_other":     tokenOther,
        "reason":          reason,
    }
    return json.Marshal(payload)
}

func orderPair(a, b string) (string, string) {
    if a < b {
        return a, b
    }
    return b, a
}
