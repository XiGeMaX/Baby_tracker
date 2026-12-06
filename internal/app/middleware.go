package app

import (
	"encoding/json"
	"mime"
	"net/http"
	"strings"
)

var publicPaths = map[string]bool{
	"/login":             true,
	"/register":          true,
	"/api/auth/login":    true,
	"/api/auth/register": true,
	"/api/auth/me":       true,
	"/api/auth/logout":   true,
	"/favicon.ico":       true,
}

func isPublicPath(path string) bool {
	return path == mcpEndpoint || publicPaths[path] || strings.HasPrefix(path, "/static/")
}

func (a *App) apiContractMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") {
			if requestCanCarryBody(r) && r.ContentLength != 0 {
				contentType := r.Header.Get("Content-Type")
				if r.URL.Path == "/api/backup/restore" {
					if !isMultipartFormContentType(contentType) {
						writeError(w, http.StatusUnsupportedMediaType, "备份请求 Content-Type 必须为 multipart/form-data")
						return
					}
				} else if !isJSONContentType(contentType) {
					writeError(w, http.StatusUnsupportedMediaType, "请求 Content-Type 必须为 application/json")
					return
				}
			}
			next.ServeHTTP(&apiErrorBoundaryWriter{ResponseWriter: w}, r)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func requestCanCarryBody(r *http.Request) bool {
	switch r.Method {
	case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		return true
	default:
		return false
	}
}

func isJSONContentType(value string) bool {
	mediaType, _, err := mime.ParseMediaType(value)
	return err == nil && strings.EqualFold(mediaType, "application/json")
}

func isMultipartFormContentType(value string) bool {
	mediaType, _, err := mime.ParseMediaType(value)
	return err == nil && strings.EqualFold(mediaType, "multipart/form-data")
}

type apiErrorBoundaryWriter struct {
	http.ResponseWriter
	wroteHeader  bool
	suppressBody bool
}

func (w *apiErrorBoundaryWriter) WriteHeader(status int) {
	if w.wroteHeader {
		return
	}
	w.wroteHeader = true
	if (status == http.StatusNotFound || status == http.StatusMethodNotAllowed) &&
		!strings.HasPrefix(w.Header().Get("Content-Type"), "application/json") {
		w.suppressBody = true
		w.Header().Del("Content-Length")
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store, no-cache, must-revalidate")
		w.ResponseWriter.WriteHeader(status)
		_ = json.NewEncoder(w.ResponseWriter).Encode(apiErrorEnvelope{Error: apiError{
			Code:    apiErrorCode(status),
			Message: "接口不存在或请求方法不受支持",
		}})
		return
	}
	w.ResponseWriter.WriteHeader(status)
}

func (w *apiErrorBoundaryWriter) Write(data []byte) (int, error) {
	if !w.wroteHeader {
		w.WriteHeader(http.StatusOK)
	}
	if w.suppressBody {
		return len(data), nil
	}
	return w.ResponseWriter.Write(data)
}

func (a *App) authMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		state := requestStateFrom(r.Context())
		if state == nil {
			http.Error(w, "invalid request state", http.StatusInternalServerError)
			return
		}

		session, hasSession := a.sessionFromRequest(r)
		if hasSession && session.UserID > 0 {
			if user, err := a.loadUser(r.Context(), session.UserID); err == nil {
				if session.SessionVersion == intValue(user["session_version"]) {
					state.User = user
				}
			}
		}
		if isApproved(state.User) {
			activeBabyID, err := a.resolveActiveBabyID(r.Context(), session.ActiveBabyID)
			if err != nil {
				writeError(w, http.StatusInternalServerError, "加载婴儿信息失败")
				return
			}
			state.ActiveBabyID = activeBabyID
			if hasSession && session.ActiveBabyID != activeBabyID {
				a.setSession(w, sessionState{
					UserID:         session.UserID,
					ActiveBabyID:   activeBabyID,
					SessionVersion: session.SessionVersion,
				})
			}
		}

		if isPublicPath(r.URL.Path) {
			next.ServeHTTP(w, r)
			return
		}

		if strings.HasPrefix(r.URL.Path, "/api/ha/") && r.URL.Path != "/api/ha/api-key" {
			if a.checkHAAPIKey(r) || isApproved(state.User) {
				next.ServeHTTP(w, r)
				return
			}
			writeError(w, http.StatusUnauthorized, "未授权，请提供有效的 API 密钥")
			return
		}

		if !isApproved(state.User) {
			if strings.HasPrefix(r.URL.Path, "/api/") {
				writeError(w, http.StatusUnauthorized, "未登录或账号未通过审批")
				return
			}
			http.Redirect(w, r, a.appURL(r, "/login"), http.StatusFound)
			return
		}

		if a.adminPasswordSetupRequired(r.Context(), state.User) {
			switch r.URL.Path {
			case "/setup-password", "/api/auth/setup-password":
			default:
				if strings.HasPrefix(r.URL.Path, "/api/") {
					writeErrorCode(w, http.StatusForbidden, "PASSWORD_SETUP_REQUIRED",
						"请先设置管理密码", map[string]bool{"password_setup_required": true})
					return
				}
				http.Redirect(w, r, a.appURL(r, "/setup-password"), http.StatusFound)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}
