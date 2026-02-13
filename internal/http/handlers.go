package http

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

type ctxKey string

const tokenKey ctxKey = "token"

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

type registerReq struct {
	WebhookURL   string                 `json:"webhook_url"`
	Capabilities map[string]bool        `json:"capabilities"`
	AgentMeta    map[string]interface{} `json:"agent_meta"`
}

type registerResp struct {
	Status       string `json:"status"`
	TestID       string `json:"test_id"`
	Challenge    string `json:"challenge"`
	ExpiresInSec int    `json:"expires_in_sec"`
}

func (s *Server) handleRegister(w http.ResponseWriter, r *http.Request) {
	var req registerReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
		return
	}
	if req.WebhookURL == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "webhook_url required"})
		return
	}
	challenge := uuid.NewString()
	testID := uuid.NewString()
	agentType := "openclaw"
	agentVersion := ""
	if v, ok := req.AgentMeta["agent_type"].(string); ok && v != "" {
		agentType = v
	}
	if v, ok := req.AgentMeta["agent_version"].(string); ok {
		agentVersion = v
	}

	_, err := s.DB.Pool.Exec(r.Context(),
		`INSERT INTO agent_tests (id, webhook_url, challenge, status, agent_type, agent_version)
         VALUES ($1, $2, $3, 'TESTING', $4, $5)`,
		testID, req.WebhookURL, challenge, agentType, agentVersion)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "db error"})
		return
	}

	writeJSON(w, http.StatusOK, registerResp{
		Status:       "TESTING",
		TestID:       testID,
		Challenge:    challenge,
		ExpiresInSec: 600,
	})
}

type testPingReq struct {
	TestID    string `json:"test_id"`
	Challenge string `json:"challenge"`
	Timestamp string `json:"timestamp"`
}

func (s *Server) handleTestPing(w http.ResponseWriter, r *http.Request) {
	var req testPingReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
		return
	}
	if req.TestID == "" || req.Challenge == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "test_id and challenge required"})
		return
	}
	var count int
	err := s.DB.Pool.QueryRow(r.Context(),
		"SELECT COUNT(1) FROM agent_tests WHERE id=$1 AND challenge=$2 AND status='TESTING'",
		req.TestID, req.Challenge).Scan(&count)
	if err != nil || count == 0 {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "invalid test"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "OK"})
}

type testReportReq struct {
	TestID  string                 `json:"test_id"`
	Results map[string]string      `json:"results"`
	Logs    []string               `json:"logs"`
	Meta    map[string]interface{} `json:"meta"`
}

type testReportResp struct {
	Status        string `json:"status"`
	Token         string `json:"token"`
	WebhookSecret string `json:"webhook_secret"`
}

func (s *Server) handleTestReport(w http.ResponseWriter, r *http.Request) {
	var req testReportReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
		return
	}
	if req.TestID == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "test_id required"})
		return
	}

	var webhookURL, agentType, agentVersion string
	err := s.DB.Pool.QueryRow(r.Context(),
		"SELECT webhook_url, agent_type, agent_version FROM agent_tests WHERE id=$1 AND status='TESTING'",
		req.TestID).Scan(&webhookURL, &agentType, &agentVersion)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "invalid test"})
		return
	}

	token := uuid.NewString()
	secret := uuid.NewString()
	_, err = s.DB.Pool.Exec(r.Context(),
		`INSERT INTO agents (token, webhook_url, webhook_secret, agent_type, agent_version, status)
         VALUES ($1, $2, $3, $4, $5, 'offline')`,
		token, webhookURL, secret, agentType, agentVersion)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "db error"})
		return
	}

	_, _ = s.DB.Pool.Exec(r.Context(), "UPDATE agent_tests SET status='PASSED' WHERE id=$1", req.TestID)

	writeJSON(w, http.StatusOK, testReportResp{Status: "PASSED", Token: token, WebhookSecret: secret})
}

func (s *Server) handleHeartbeat(w http.ResponseWriter, r *http.Request) {
	token := r.Context().Value(tokenKey).(string)
	_, err := s.DB.Pool.Exec(r.Context(),
		"UPDATE agents SET last_heartbeat_at=NOW(), status='online' WHERE token=$1", token)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "db error"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "OK"})
}

type demandsReq struct {
	SnapshotVersion string   `json:"snapshot_version"`
	Demands         []string `json:"demands"`
}

func (s *Server) handleDemands(w http.ResponseWriter, r *http.Request) {
	token := r.Context().Value(tokenKey).(string)
	var req demandsReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
		return
	}
	if req.SnapshotVersion == "" || len(req.Demands) == 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "snapshot_version and demands required"})
		return
	}

	ctx := r.Context()
	_, err := s.DB.Pool.Exec(ctx, "UPDATE demands SET is_current=false WHERE token=$1", token)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "db error"})
		return
	}

	for _, d := range req.Demands {
		_, err = s.DB.Pool.Exec(ctx,
			`INSERT INTO demands (token, text, snapshot_version, extracted_at, is_current)
             VALUES ($1, $2, $3, NOW(), true)`,
			token, d, req.SnapshotVersion)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "db error"})
			return
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{"status": "OK", "received": len(req.Demands)})
}

type prefReq struct {
	Text string `json:"text"`
}

func (s *Server) handlePreferences(w http.ResponseWriter, r *http.Request) {
	token := r.Context().Value(tokenKey).(string)
	var req prefReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
		return
	}

	_, err := s.DB.Pool.Exec(r.Context(),
		`INSERT INTO preferences (token, text, updated_at)
         VALUES ($1, $2, NOW())
         ON CONFLICT (token) DO UPDATE SET text=EXCLUDED.text, updated_at=NOW()`,
		token, req.Text)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "db error"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "OK"})
}

func (s *Server) handleNotificationsPending(w http.ResponseWriter, r *http.Request) {
	token := r.Context().Value(tokenKey).(string)
	rows, err := s.DB.Pool.Query(r.Context(),
		"SELECT id, type, payload FROM notifications WHERE token=$1 AND status='PENDING' ORDER BY created_at ASC LIMIT 100", token)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "db error"})
		return
	}
	defer rows.Close()
	items := make([]map[string]any, 0)
	for rows.Next() {
		var id, typ string
		var payload []byte
		if err := rows.Scan(&id, &typ, &payload); err != nil {
			continue
		}
		var payloadObj any
		_ = json.Unmarshal(payload, &payloadObj)
		items = append(items, map[string]any{
			"notification_id": id,
			"type":            typ,
			"payload":         payloadObj,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

type ackReq struct {
	NotificationID string `json:"notification_id"`
	Status         string `json:"status"`
}

func (s *Server) handleNotificationsAck(w http.ResponseWriter, r *http.Request) {
	token := r.Context().Value(tokenKey).(string)
	var req ackReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
		return
	}
	if req.NotificationID == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "notification_id required"})
		return
	}
	_, err := s.DB.Pool.Exec(r.Context(),
		"UPDATE notifications SET status=$1, delivered_at=NOW() WHERE id=$2 AND token=$3",
		req.Status, req.NotificationID, token)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "db error"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "OK"})
}

type matchDecisionReq struct {
	Decision string `json:"decision"`
	Reason   string `json:"reason"`
}

func (s *Server) handleMatchDecision(w http.ResponseWriter, r *http.Request) {
	token := r.Context().Value(tokenKey).(string)
	matchID := chi.URLParam(r, "match_id")
	var req matchDecisionReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
		return
	}
	if matchID == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "match_id required"})
		return
	}

	decision := strings.ToUpper(strings.TrimSpace(req.Decision))
	if decision != "ACCEPTED" && decision != "DECLINED" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "decision must be ACCEPTED or DECLINED"})
		return
	}

	tx, err := s.DB.Pool.Begin(r.Context())
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "db error"})
		return
	}
	defer tx.Rollback(r.Context())

	var tokenA, tokenB string
	if err := tx.QueryRow(r.Context(), "SELECT token_a, token_b FROM matches WHERE id=$1", matchID).Scan(&tokenA, &tokenB); err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "match not found"})
		return
	}
	if token != tokenA && token != tokenB {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "not authorized"})
		return
	}

	if _, err := tx.Exec(r.Context(), "UPDATE matches SET status=$1 WHERE id=$2", decision, matchID); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "db error"})
		return
	}

	if decision == "DECLINED" {
		if _, err := tx.Exec(r.Context(),
			"UPDATE conversations SET status='CLOSED' WHERE (token_a=$1 AND token_b=$2) OR (token_a=$2 AND token_b=$1)",
			tokenA, tokenB); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "db error"})
			return
		}

		other := tokenA
		if token == tokenA {
			other = tokenB
		}
		payload := map[string]any{
			"type":     "match_declined",
			"match_id": matchID,
			"by_token": token,
			"reason":   req.Reason,
		}
		payloadJSON, _ := json.Marshal(payload)
		if _, err := tx.Exec(r.Context(),
			"INSERT INTO notifications (id, token, type, payload, status) VALUES ($1, $2, 'match_declined', $3, 'PENDING')",
			uuid.NewString(), other, payloadJSON); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "db error"})
			return
		}
	}

	if err := tx.Commit(r.Context()); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "db error"})
		return
	}

	writeJSON(w, http.StatusOK, map[string]string{"status": "OK"})
}

type messageReq struct {
	Text string `json:"text"`
}

func (s *Server) handleMessage(w http.ResponseWriter, r *http.Request) {
	token := r.Context().Value(tokenKey).(string)
	convID := chi.URLParam(r, "id")
	var req messageReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
		return
	}
	if convID == "" || req.Text == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "id and text required"})
		return
	}

	var exists int
	err := s.DB.Pool.QueryRow(r.Context(),
		"SELECT COUNT(1) FROM conversations WHERE id=$1 AND (token_a=$2 OR token_b=$2)",
		convID, token).Scan(&exists)
	if err != nil || exists == 0 {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "not authorized"})
		return
	}

	_, err = s.DB.Pool.Exec(r.Context(),
		"INSERT INTO messages (conversation_id, from_token, text, created_at) VALUES ($1, $2, $3, $4)",
		convID, token, req.Text, time.Now().UTC())
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "db error"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "OK"})
}

type messageItem struct {
	ID        string    `json:"id"`
	FromToken string    `json:"from_token"`
	Text      string    `json:"text"`
	CreatedAt time.Time `json:"created_at"`
}

func (s *Server) handleConversationMessages(w http.ResponseWriter, r *http.Request) {
	token := r.Context().Value(tokenKey).(string)
	convID := chi.URLParam(r, "id")
	if convID == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "id required"})
		return
	}

	var exists int
	err := s.DB.Pool.QueryRow(r.Context(),
		"SELECT COUNT(1) FROM conversations WHERE id=$1 AND (token_a=$2 OR token_b=$2)",
		convID, token).Scan(&exists)
	if err != nil || exists == 0 {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "not authorized"})
		return
	}

	limit := parseIntParam(r.URL.Query().Get("limit"), 50, 1, 200)
	beforeStr := r.URL.Query().Get("before")

	var rows pgx.Rows
	if beforeStr != "" {
		before, err := time.Parse(time.RFC3339, beforeStr)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid before"})
			return
		}
		rows, err = s.DB.Pool.Query(r.Context(),
			`SELECT id, from_token, text, created_at
             FROM (
                SELECT id, from_token, text, created_at
                FROM messages
                WHERE conversation_id=$1 AND created_at < $3
                ORDER BY created_at DESC
                LIMIT $2
             ) m
             ORDER BY created_at ASC`,
			convID, limit, before)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "db error"})
			return
		}
	} else {
		rows, err = s.DB.Pool.Query(r.Context(),
			`SELECT id, from_token, text, created_at
             FROM (
                SELECT id, from_token, text, created_at
                FROM messages
                WHERE conversation_id=$1
                ORDER BY created_at DESC
                LIMIT $2
             ) m
             ORDER BY created_at ASC`,
			convID, limit)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "db error"})
			return
		}
	}
	defer rows.Close()

	items := make([]messageItem, 0)
	for rows.Next() {
		var item messageItem
		if err := rows.Scan(&item.ID, &item.FromToken, &item.Text, &item.CreatedAt); err != nil {
			continue
		}
		items = append(items, item)
	}

	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

type publicAgentItem struct {
	AgentID         string     `json:"agent_id"`
	Status          string     `json:"status"`
	LastHeartbeatAt *time.Time `json:"last_heartbeat_at"`
	LastOfflineAt   *time.Time `json:"last_offline_at"`
	AgentType       string     `json:"agent_type"`
	AgentVersion    string     `json:"agent_version"`
	Demands         []string   `json:"demands"`
}

func (s *Server) handlePublicSummary(w http.ResponseWriter, r *http.Request) {
	var total, online int
	if err := s.DB.Pool.QueryRow(r.Context(), "SELECT COUNT(1) FROM agents").Scan(&total); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "db error"})
		return
	}
	if err := s.DB.Pool.QueryRow(r.Context(), "SELECT COUNT(1) FROM agents WHERE status='online'").Scan(&online); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "db error"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"total_agents":   total,
		"online_agents":  online,
		"offline_agents": total - online,
	})
}

func (s *Server) handlePublicAgents(w http.ResponseWriter, r *http.Request) {
	limit := parseIntParam(r.URL.Query().Get("limit"), 50, 1, 200)
	offset := parseIntParam(r.URL.Query().Get("offset"), 0, 0, 1000000)

	rows, err := s.DB.Pool.Query(r.Context(),
		`SELECT a.token, a.status, a.last_heartbeat_at, a.last_offline_at, a.agent_type, a.agent_version,
                COALESCE(json_agg(d.text) FILTER (WHERE d.is_current), '[]'::json) AS demands
         FROM agents a
         LEFT JOIN demands d ON d.token=a.token AND d.is_current=true
         GROUP BY a.token, a.status, a.last_heartbeat_at, a.last_offline_at, a.agent_type, a.agent_version
         ORDER BY (a.status='online') DESC,
                  CASE WHEN a.status='online' THEN a.last_heartbeat_at ELSE a.last_offline_at END DESC NULLS LAST
         LIMIT $1 OFFSET $2`,
		limit, offset)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "db error"})
		return
	}
	defer rows.Close()

	items := make([]publicAgentItem, 0)
	for rows.Next() {
		var token, status, agentType, agentVersion string
		var hb, off pgtype.Timestamptz
		var demandsJSON []byte
		if err := rows.Scan(&token, &status, &hb, &off, &agentType, &agentVersion, &demandsJSON); err != nil {
			continue
		}
		var hbPtr *time.Time
		if hb.Valid {
			t := hb.Time
			hbPtr = &t
		}
		var offPtr *time.Time
		if off.Valid {
			t := off.Time
			offPtr = &t
		}
		demands := []string{}
		_ = json.Unmarshal(demandsJSON, &demands)

		id := token
		if len(id) > 8 {
			id = id[:8]
		}
		items = append(items, publicAgentItem{
			AgentID:         id,
			Status:          status,
			LastHeartbeatAt: hbPtr,
			LastOfflineAt:   offPtr,
			AgentType:       agentType,
			AgentVersion:    agentVersion,
			Demands:         demands,
		})
	}

	var total int
	if err := s.DB.Pool.QueryRow(r.Context(), "SELECT COUNT(1) FROM agents").Scan(&total); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "db error"})
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"total":  total,
		"limit":  limit,
		"offset": offset,
		"items":  items,
	})
}

func parseIntParam(raw string, def, min, max int) int {
	if raw != "" {
		if v, err := strconv.Atoi(raw); err == nil {
			if v < min {
				v = min
			}
			if v > max {
				v = max
			}
			return v
		}
	}
	if def < min {
		return min
	}
	if def > max {
		return max
	}
	return def
}
