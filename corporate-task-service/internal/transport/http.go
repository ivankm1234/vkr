package transport

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"corporate-task-service/internal/model"
	"corporate-task-service/internal/service"
	"corporate-task-service/internal/store"
)

type contextKey string

const userContextKey contextKey = "user"

// Service описывает прикладной слой, необходимый транспортному уровню.
// Транспорт зависит от этого интерфейса, а не от конкретной реализации
// *service.Service, что позволяет в модульных тестах подменять сервис
// тестовым дублёром (mock) и проверять обработчики в изоляции.
// Конкретный тип *service.Service удовлетворяет интерфейсу, поэтому
// рабочий код (cmd/server) изменять не требуется.
type Service interface {
	Register(input service.RegisterInput) (model.User, error)
	Login(input service.LoginInput) (string, model.User, error)
	GetUserByToken(token string) (model.User, error)
	ListUsers() []model.User
	CreateTask(actor model.User, input service.CreateTaskInput) (model.Task, error)
	ListTasks(status string, assigneeID int64) []model.Task
	UpdateTask(taskID int64, input service.UpdateTaskInput) (model.Task, error)
	AnalyticsOverview() model.AnalyticsOverview
}

type HTTPHandler struct {
	svc Service
	mux *http.ServeMux
}

func NewHTTPHandler(svc Service) http.Handler {
	h := &HTTPHandler{
		svc: svc,
		mux: http.NewServeMux(),
	}
	h.routes()
	return h
}

func (h *HTTPHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h.mux.ServeHTTP(w, r)
}

func (h *HTTPHandler) routes() {
	h.mux.HandleFunc("/healthz", h.handleHealth)
	h.mux.HandleFunc("/api/v1/auth/register", h.handleRegister)
	h.mux.HandleFunc("/api/v1/auth/login", h.handleLogin)
	h.mux.HandleFunc("/api/v1/users", h.withAuth(h.handleListUsers))
	h.mux.HandleFunc("/api/v1/tasks", h.withAuth(h.handleTasks))
	h.mux.HandleFunc("/api/v1/tasks/", h.withAuth(h.handleTaskByID))
	h.mux.HandleFunc("/api/v1/analytics/overview", h.withAuth(h.handleAnalyticsOverview))
}

func (h *HTTPHandler) withAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("Authorization")
		token := strings.TrimSpace(strings.TrimPrefix(auth, "Bearer "))
		user, err := h.svc.GetUserByToken(token)
		if err != nil {
			writeError(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		ctx := context.WithValue(r.Context(), userContextKey, user)
		next(w, r.WithContext(ctx))
	}
}

func (h *HTTPHandler) handleHealth(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (h *HTTPHandler) handleRegister(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var in struct {
		Name     string     `json:"name"`
		Email    string     `json:"email"`
		Password string     `json:"password"`
		Role     model.Role `json:"role"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	user, err := h.svc.Register(service.RegisterInput{
		Name:     in.Name,
		Email:    in.Email,
		Password: in.Password,
		Role:     in.Role,
	})
	if err != nil {
		switch {
		case errors.Is(err, service.ErrEmailAlreadyUsed):
			writeError(w, http.StatusConflict, "email already used")
		case errors.Is(err, service.ErrValidation):
			writeError(w, http.StatusBadRequest, "validation failed")
		default:
			writeError(w, http.StatusInternalServerError, "internal error")
		}
		return
	}
	writeJSON(w, http.StatusCreated, user)
}

func (h *HTTPHandler) handleLogin(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var in struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	token, user, err := h.svc.Login(service.LoginInput{Email: in.Email, Password: in.Password})
	if err != nil {
		writeError(w, http.StatusUnauthorized, "invalid credentials")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"token": token,
		"user":  user,
	})
}

func (h *HTTPHandler) handleListUsers(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	writeJSON(w, http.StatusOK, h.svc.ListUsers())
}

func (h *HTTPHandler) handleTasks(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		status := strings.TrimSpace(r.URL.Query().Get("status"))
		assigneeID, _ := strconv.ParseInt(r.URL.Query().Get("assigneeId"), 10, 64)
		writeJSON(w, http.StatusOK, h.svc.ListTasks(status, assigneeID))
	case http.MethodPost:
		user := userFromContext(r.Context())
		if user.ID == 0 {
			writeError(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		var in struct {
			Title       string             `json:"title"`
			Description string             `json:"description"`
			Priority    model.TaskPriority `json:"priority"`
			AssigneeID  int64              `json:"assigneeId"`
			DueDate     *string            `json:"dueDate"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			writeError(w, http.StatusBadRequest, "invalid json")
			return
		}
		var dueDate *time.Time
		if in.DueDate != nil {
			dt, err := time.Parse(time.RFC3339, *in.DueDate)
			if err != nil {
				writeError(w, http.StatusBadRequest, "invalid dueDate; use RFC3339")
				return
			}
			dueDate = &dt
		}
		task, err := h.svc.CreateTask(user, service.CreateTaskInput{
			Title:       in.Title,
			Description: in.Description,
			Priority:    in.Priority,
			AssigneeID:  in.AssigneeID,
			DueDate:     dueDate,
		})
		if err != nil {
			if errors.Is(err, service.ErrValidation) {
				writeError(w, http.StatusBadRequest, "validation failed")
				return
			}
			writeError(w, http.StatusInternalServerError, "internal error")
			return
		}
		writeJSON(w, http.StatusCreated, task)
	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (h *HTTPHandler) handleTaskByID(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPatch {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	idStr := strings.TrimPrefix(r.URL.Path, "/api/v1/tasks/")
	taskID, err := strconv.ParseInt(idStr, 10, 64)
	if err != nil || taskID <= 0 {
		writeError(w, http.StatusBadRequest, "invalid task id")
		return
	}

	var in struct {
		Title        *string             `json:"title"`
		Description  *string             `json:"description"`
		Status       *model.TaskStatus   `json:"status"`
		Priority     *model.TaskPriority `json:"priority"`
		AssigneeID   *int64              `json:"assigneeId"`
		DueDate      *string             `json:"dueDate"`
		ClearDueDate bool                `json:"clearDueDate"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	var dueDatePtr **time.Time
	if in.ClearDueDate {
		var nilValue *time.Time
		dueDatePtr = &nilValue
	} else if in.DueDate != nil {
		dt, err := time.Parse(time.RFC3339, *in.DueDate)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid dueDate; use RFC3339")
			return
		}
		tmp := &dt
		dueDatePtr = &tmp
	}

	task, err := h.svc.UpdateTask(taskID, service.UpdateTaskInput{
		Title:       in.Title,
		Description: in.Description,
		Status:      in.Status,
		Priority:    in.Priority,
		AssigneeID:  in.AssigneeID,
		DueDate:     dueDatePtr,
	})
	if err != nil {
		switch {
		case errors.Is(err, service.ErrValidation):
			writeError(w, http.StatusBadRequest, "validation failed")
		case errors.Is(err, store.ErrNotFound):
			writeError(w, http.StatusNotFound, "task not found")
		default:
			writeError(w, http.StatusInternalServerError, "internal error")
		}
		return
	}
	writeJSON(w, http.StatusOK, task)
}

func (h *HTTPHandler) handleAnalyticsOverview(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	writeJSON(w, http.StatusOK, h.svc.AnalyticsOverview())
}

func userFromContext(ctx context.Context) model.User {
	u, ok := ctx.Value(userContextKey).(model.User)
	if !ok {
		return model.User{}
	}
	return u
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}
