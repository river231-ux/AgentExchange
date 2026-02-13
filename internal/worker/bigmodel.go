package worker

import (
    "bytes"
    "context"
    "encoding/json"
    "fmt"
    "io"
    "log"
    "net/http"
    "strings"
    "time"
)

const (
    bigModelURL            = "https://open.bigmodel.cn/api/paas/v4/chat/completions"
    bigModelFallbackModel  = "glm-4.7-FlashX"
    bigModelTimeout        = 45 * time.Second
    bigModelMaxAttempts    = 3
    bigModelRetryBaseDelay = 1 * time.Second
)

type chatMessage struct {
    Role    string `json:"role"`
    Content string `json:"content"`
}

type chatReq struct {
    Model       string        `json:"model"`
    Messages    []chatMessage `json:"messages"`
    Temperature float64       `json:"temperature"`
}

type chatResp struct {
    Choices []struct {
        Message struct {
            Content string `json:"content"`
        } `json:"message"`
    } `json:"choices"`
}

type matchResp struct {
    Matches []MatchCandidate `json:"matches"`
}

func (w *Worker) callBigModel(ctx context.Context, tokens []TokenData, blocked []BlockedPair) ([]MatchCandidate, error) {
    if w.Config.BigModelAPIKey == "" {
        return nil, fmt.Errorf("BIGMODEL_API_KEY missing")
    }

    models := []string{w.Config.ModelName}
    if strings.TrimSpace(w.Config.ModelName) == "" {
        models = []string{bigModelFallbackModel}
    } else if w.Config.ModelName != bigModelFallbackModel {
        models = append(models, bigModelFallbackModel)
    }

    var lastErr error
    for _, model := range models {
        matches, err := w.callBigModelWithRetry(ctx, model, tokens, blocked)
        if err == nil {
            return matches, nil
        }
        lastErr = err
        log.Printf("[worker] bigmodel model=%s failed: %v", model, err)
    }
    return nil, lastErr
}

func (w *Worker) callBigModelWithRetry(ctx context.Context, model string, tokens []TokenData, blocked []BlockedPair) ([]MatchCandidate, error) {
    bodyBytes, err := buildBigModelBody(model, tokens, blocked)
    if err != nil {
        return nil, err
    }

    if len(bodyBytes) > 0 {
        sample := string(bodyBytes)
        if len(sample) > 2000 {
            sample = sample[:2000] + "..."
        }
        log.Printf("[worker] bigmodel request model=%s payload sample: %s", model, sample)
    }
    log.Printf("[worker] bigmodel request model=%s size bytes=%d", model, len(bodyBytes))

    var lastErr error
    for attempt := 1; attempt <= bigModelMaxAttempts; attempt++ {
        attemptCtx, cancel := context.WithTimeout(ctx, bigModelTimeout)
        matches, err := w.callBigModelOnce(attemptCtx, model, bodyBytes, attempt, bigModelMaxAttempts)
        cancel()
        if err == nil {
            if len(matches) == 0 {
                log.Printf("[worker] bigmodel success model=%s attempt=%d/%d matches=0 (empty)", model, attempt, bigModelMaxAttempts)
            } else {
                log.Printf("[worker] bigmodel success model=%s attempt=%d/%d matches=%d", model, attempt, bigModelMaxAttempts, len(matches))
            }
            return matches, nil
        }
        lastErr = err
        if attempt < bigModelMaxAttempts {
            delay := bigModelRetryBaseDelay * time.Duration(attempt)
            log.Printf("[worker] bigmodel retrying model=%s attempt=%d/%d after=%s err=%v", model, attempt, bigModelMaxAttempts, delay, err)
            select {
            case <-time.After(delay):
            case <-ctx.Done():
                return nil, ctx.Err()
            }
        }
    }
    return nil, lastErr
}

func (w *Worker) callBigModelOnce(ctx context.Context, model string, bodyBytes []byte, attempt, maxAttempts int) ([]MatchCandidate, error) {
    req, err := http.NewRequestWithContext(ctx, http.MethodPost, bigModelURL, bytes.NewReader(bodyBytes))
    if err != nil {
        return nil, err
    }
    req.Header.Set("Content-Type", "application/json")
    req.Header.Set("Authorization", "Bearer "+w.Config.BigModelAPIKey)

    resp, err := w.Client.Do(req)
    if err != nil {
        return nil, err
    }
    defer resp.Body.Close()

    raw, _ := io.ReadAll(resp.Body)
    if resp.StatusCode < 200 || resp.StatusCode >= 300 {
        log.Printf("[worker] bigmodel non-2xx model=%s attempt=%d/%d status=%d body=%s", model, attempt, maxAttempts, resp.StatusCode, string(raw))
        return nil, fmt.Errorf("bigmodel status %d: %s", resp.StatusCode, string(raw))
    }

    var cr chatResp
    if err := json.Unmarshal(raw, &cr); err != nil {
        log.Printf("[worker] bigmodel parse error model=%s attempt=%d/%d: %v", model, attempt, maxAttempts, err)
        return nil, err
    }
    if len(cr.Choices) == 0 {
        return nil, fmt.Errorf("bigmodel empty choices")
    }

    content := strings.TrimSpace(cr.Choices[0].Message.Content)
    jsonText := extractJSON(content)
    if jsonText == "" {
        return nil, fmt.Errorf("bigmodel response missing json")
    }

    var mr matchResp
    if err := json.Unmarshal([]byte(jsonText), &mr); err != nil {
        return nil, err
    }
    return mr.Matches, nil
}

func buildBigModelBody(model string, tokens []TokenData, blocked []BlockedPair) ([]byte, error) {
    input := map[string]any{
        "tokens":        tokens,
        "blocked_pairs": blocked,
    }
    inputJSON, _ := json.Marshal(input)

    system := "You are a matching agent. Only return JSON. Output must be: {\"matches\":[{\"token_a\":...,\"token_b\":...,\"reason\":...,\"confidence\":0-1}]}. Do not include any extra text. Only return meaningful matches. If no good matches, return {\"matches\":[]}."
    user := "Input:\n" + string(inputJSON)

    reqBody := chatReq{
        Model: model,
        Messages: []chatMessage{
            {Role: "system", Content: system},
            {Role: "user", Content: user},
        },
        Temperature: 0.2,
    }

    return json.Marshal(reqBody)
}

func extractJSON(s string) string {
    start := strings.Index(s, "{")
    end := strings.LastIndex(s, "}")
    if start == -1 || end == -1 || end <= start {
        return ""
    }
    return s[start : end+1]
}
