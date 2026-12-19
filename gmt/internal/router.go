package internal

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"time"

	"github.com/gogu-x/gogs/gmt/web"
	"github.com/gogu-x/tree"
)

// router 校验项目及操作凭证，审批使用独立身份。
func (s *GMTActor) router() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/v1/gmt/lookup", s.lookup)
	mux.HandleFunc("GET /api/v1/gmt/commands", s.endpoint(s.catalog, readAccess))
	mux.HandleFunc("POST /api/v1/gmt/preview", s.endpoint(s.preview, readAccess, s.verifyTargets))
	mux.HandleFunc("POST /api/v1/gmt/query", s.endpoint(s.query, readAccess, s.verifyTargets))
	mux.HandleFunc("GET /api/v1/gmt/snapshot", s.endpoint(s.snapshot, readAccess))
	mux.HandleFunc("POST /api/v1/gmt/servers", s.endpoint(s.saveZone, operatorAccess))
	mux.HandleFunc("PUT /api/v1/gmt/servers/{id}", s.endpoint(s.saveZone, operatorAccess))
	mux.HandleFunc("POST /api/v1/gmt/tasks", s.endpoint(s.submit, operatorAccess, s.verifyTargets))
	mux.HandleFunc("POST /api/v1/gmt/tasks/{id}/{decision}", s.endpoint(s.review, reviewAccess))
	site := http.NewServeMux()
	static := web.Handler()
	site.Handle("GET /{$}", static)
	site.Handle("GET /assets/", static)
	site.HandleFunc("GET /api/v1/gmt/project", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"id": s.project})
	})
	site.Handle("/api/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {

		if r.Header.Get("X-Project-ID") != s.project {
			http.Error(w, "project_mismatch", 403)
			return
		}
		path := "verify"
		if r.Method == "POST" && r.URL.Path == "/api/v1/gmt/exchange" {
			path = "exchange"
		}
		reply, err := centerRequest(r.Context(), s.center, path, r.Header.Get("Authorization"), s.project)
		if err != nil {
			http.Error(w, "unauthorized", 401)
			return
		}
		if path == "exchange" {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(reply)
			return
		}
		r = r.WithContext(context.WithValue(r.Context(), identityKey{}, reply.User))
		r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
		mux.ServeHTTP(w, r)
	}))
	site.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) })
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		site.ServeHTTP(w, r)
	})
}

type access uint8

const (
	readAccess access = iota
	operatorAccess
	reviewAccess
)

type webRequest struct {
	user                   centerUser
	input                  commandInput
	accounts               map[uint64]role            // 仅当前任务的归属校验。
	action                 func(*webRequest) response // 已通过认证的固定路由。
	body                   []byte                     // HTTP 层完成读取，避免网络阻塞 Actor。
	username, id, decision string
	create, approver       bool
}
type response struct {
	async  func(func(response))
	data   any
	code   string
	status int
}

// endpoint 读取有限长度的请求体，等待业务结果后在 HTTP 协程写回。
func (s *GMTActor) endpoint(action func(*webRequest) response, role access, prepare ...func(*http.Request, *webRequest) response) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := r.Context().Value(identityKey{}).(centerUser)
		approver := user.Approver
		if role != readAccess && approver != (role == reviewAccess) {
			http.Error(w, "forbidden", 403)
			return
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, "invalid", 400)
			return
		}
		msg := &webRequest{user: user, username: user.Username, action: action, body: body, id: r.PathValue("id"), decision: r.PathValue("decision"), create: r.Method == "POST", approver: approver}
		for _, check := range prepare {
			if result := check(r, msg); result.code != "" {
				http.Error(w, result.code, result.status)
				return
			}
		}
		v, err := tree.Request(s.self, msg).AwaitTimeout(14 * time.Second)
		result, ok := v.(response)
		if !ok || err != nil {
			http.Error(w, "unavailable", 503)
			return
		}
		if result.code != "" {
			http.Error(w, result.code, result.status)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(result.data)
	}
}
