package http

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"agentexchange/internal/db"
)

type Server struct {
	DB *db.DB
}

func NewServer(db *db.DB) *Server {
	return &Server{DB: db}
}

func (s *Server) Router() http.Handler {
	r := chi.NewRouter()
	r.Use(middleware.RequestID)
	r.Use(middleware.RealIP)
	r.Use(middleware.Logger)
	r.Use(middleware.Recoverer)

	r.Get("/health", s.handleHealth)
	r.Get("/public/summary", s.handlePublicSummary)
	r.Get("/public/agents", s.handlePublicAgents)
	r.Post("/agents/register", s.handleRegister)
	r.Post("/agents/test/ping", s.handleTestPing)
	r.Post("/agents/test/report", s.handleTestReport)

	r.Group(func(r chi.Router) {
		r.Use(s.authMiddleware)
		r.Post("/agents/heartbeat", s.handleHeartbeat)
		r.Post("/demands", s.handleDemands)
		r.Post("/preferences", s.handlePreferences)
		r.Get("/notifications/pending", s.handleNotificationsPending)
		r.Post("/notifications/ack", s.handleNotificationsAck)
		r.Post("/matches/{match_id}/decision", s.handleMatchDecision)
		r.Get("/conversations/{id}/messages", s.handleConversationMessages)
		r.Post("/conversations/{id}/messages", s.handleMessage)
	})

	return r
}
