package worker

import (
    "bytes"
    "context"
    "crypto/hmac"
    "crypto/rand"
    "crypto/sha256"
    "encoding/hex"
    "fmt"
    "net/http"
    "time"
)

func (w *Worker) deliverPending(ctx context.Context) error {
    rows, err := w.DB.Pool.Query(ctx,
        "SELECT id, token, payload FROM notifications WHERE status='PENDING' ORDER BY created_at ASC LIMIT 100")
    if err != nil {
        return err
    }
    defer rows.Close()

    for rows.Next() {
        var id, token string
        var payload []byte
        if err := rows.Scan(&id, &token, &payload); err != nil {
            continue
        }
        _ = w.deliverNotification(ctx, NotificationItem{ID: id, Token: token, Payload: payload})
    }
    return nil
}

func (w *Worker) deliverNotification(ctx context.Context, n NotificationItem) error {
    var webhookURL, secret string
    err := w.DB.Pool.QueryRow(ctx, "SELECT webhook_url, webhook_secret FROM agents WHERE token=$1", n.Token).
        Scan(&webhookURL, &secret)
    if err != nil {
        return err
    }

    ts := fmt.Sprintf("%d", time.Now().Unix())
    nonce, _ := randomHex(12)
    sig := signWebhook(secret, ts, nonce, n.Payload)

    req, err := http.NewRequestWithContext(ctx, http.MethodPost, webhookURL, bytes.NewReader(n.Payload))
    if err != nil {
        return err
    }
    req.Header.Set("Content-Type", "application/json")
    req.Header.Set("X-AEX-Timestamp", ts)
    req.Header.Set("X-AEX-Nonce", nonce)
    req.Header.Set("X-AEX-Signature", sig)

    resp, err := w.Client.Do(req)
    if err != nil {
        return err
    }
    defer resp.Body.Close()

    if resp.StatusCode >= 200 && resp.StatusCode < 300 {
        _, _ = w.DB.Pool.Exec(ctx,
            "UPDATE notifications SET status='SENT', delivered_at=NOW() WHERE id=$1", n.ID)
    }
    return nil
}

func signWebhook(secret, timestamp, nonce string, body []byte) string {
    base := timestamp + "." + nonce + "." + string(body)
    mac := hmac.New(sha256.New, []byte(secret))
    mac.Write([]byte(base))
    return hex.EncodeToString(mac.Sum(nil))
}

func randomHex(n int) (string, error) {
    b := make([]byte, n)
    if _, err := rand.Read(b); err != nil {
        return "", err
    }
    return hex.EncodeToString(b), nil
}
