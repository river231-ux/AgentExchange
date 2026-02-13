package http

import (
    "context"
    "net/http"
    "strings"
)

func (s *Server) authMiddleware(next http.Handler) http.Handler {
    return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
        auth := r.Header.Get("Authorization")
        if auth == "" || !strings.HasPrefix(auth, "Bearer ") {
            writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "missing token"})
            return
        }
        token := strings.TrimPrefix(auth, "Bearer ")
        var count int
        err := s.DB.Pool.QueryRow(r.Context(), "SELECT COUNT(1) FROM agents WHERE token=$1", token).Scan(&count)
        if err != nil || count == 0 {
            writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "invalid token"})
            return
        }
        ctx := context.WithValue(r.Context(), tokenKey, token)
        next.ServeHTTP(w, r.WithContext(ctx))
    })
}
