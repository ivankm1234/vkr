package transport_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"corporate-task-service/internal/model"
	"corporate-task-service/internal/service"
	"corporate-task-service/internal/store"
	"corporate-task-service/internal/transport"
)

// Модульные тесты транспортного слоя проверяют HTTP-обработчики в изоляции от
// бизнес-логики и базы данных. Вместо реального *service.Service в обработчик
// передаётся тестовый дублёр mockService, реализующий интерфейс transport.Service.
// Запросы выполняются через httptest.NewRecorder без поднятия сетевого сервера,
// поэтому тест проверяет именно транспортный слой: маршрутизацию, декодирование
// запроса, отображение ошибок сервиса на HTTP-коды и формат ответа.

// mockService — настраиваемый дублёр прикладного слоя. Поведение каждого метода
// задаётся функцией-полем; незаданные методы возвращают нулевые значения.
type mockService struct {
	registerFn       func(service.RegisterInput) (model.User, error)
	loginFn          func(service.LoginInput) (string, model.User, error)
	getUserByTokenFn func(string) (model.User, error)
	listUsersFn      func() []model.User
	createTaskFn     func(model.User, service.CreateTaskInput) (model.Task, error)
	listTasksFn      func(string, int64) []model.Task
	updateTaskFn     func(int64, service.UpdateTaskInput) (model.Task, error)
	analyticsFn      func() model.AnalyticsOverview
}

func (m *mockService) Register(in service.RegisterInput) (model.User, error) {
	if m.registerFn != nil {
		return m.registerFn(in)
	}
	return model.User{}, nil
}

func (m *mockService) Login(in service.LoginInput) (string, model.User, error) {
	if m.loginFn != nil {
		return m.loginFn(in)
	}
	return "", model.User{}, nil
}

func (m *mockService) GetUserByToken(token string) (model.User, error) {
	if m.getUserByTokenFn != nil {
		return m.getUserByTokenFn(token)
	}
	return model.User{}, service.ErrUnauthorized
}

func (m *mockService) ListUsers() []model.User {
	if m.listUsersFn != nil {
		return m.listUsersFn()
	}
	return nil
}

func (m *mockService) CreateTask(actor model.User, in service.CreateTaskInput) (model.Task, error) {
	if m.createTaskFn != nil {
		return m.createTaskFn(actor, in)
	}
	return model.Task{}, nil
}

func (m *mockService) ListTasks(status string, assigneeID int64) []model.Task {
	if m.listTasksFn != nil {
		return m.listTasksFn(status, assigneeID)
	}
	return nil
}

func (m *mockService) UpdateTask(id int64, in service.UpdateTaskInput) (model.Task, error) {
	if m.updateTaskFn != nil {
		return m.updateTaskFn(id, in)
	}
	return model.Task{}, nil
}

func (m *mockService) AnalyticsOverview() model.AnalyticsOverview {
	if m.analyticsFn != nil {
		return m.analyticsFn()
	}
	return model.AnalyticsOverview{}
}

// authMock — токен всегда валиден, возвращает фиксированного пользователя.
// Используется, когда нужно «пройти» middleware авторизации и добраться до
// целевого обработчика.
func authMock(m *mockService) {
	m.getUserByTokenFn = func(string) (model.User, error) {
		return model.User{ID: 1, Email: "actor@example.com", Role: model.RoleUser}, nil
	}
}

// serve выполняет запрос к обработчику через recorder и возвращает результат.
func serve(h http.Handler, method, path, body string) *httptest.ResponseRecorder {
	var r *http.Request
	if body != "" {
		r = httptest.NewRequest(method, path, strings.NewReader(body))
	} else {
		r = httptest.NewRequest(method, path, nil)
	}
	r.Header.Set("Authorization", "Bearer any-token")
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, r)
	return rr
}

// --- handleRegister: отображение результатов сервиса на HTTP-коды -----------

func TestHandleRegister_StatusMapping(t *testing.T) {
	tests := []struct {
		name     string
		body     string
		regErr   error
		wantCode int
	}{
		{
			name:     "успех -> 201",
			body:     `{"name":"Иван","email":"i@e.com","password":"secret123"}`,
			regErr:   nil,
			wantCode: http.StatusCreated,
		},
		{
			name:     "занятый e-mail -> 409",
			body:     `{"name":"Иван","email":"i@e.com","password":"secret123"}`,
			regErr:   service.ErrEmailAlreadyUsed,
			wantCode: http.StatusConflict,
		},
		{
			name:     "ошибка валидации -> 400",
			body:     `{"name":"","email":"i@e.com","password":"123"}`,
			regErr:   service.ErrValidation,
			wantCode: http.StatusBadRequest,
		},
		{
			name:     "битый JSON -> 400 (сервис не вызывается)",
			body:     `{ broken`,
			regErr:   nil,
			wantCode: http.StatusBadRequest,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			m := &mockService{
				registerFn: func(service.RegisterInput) (model.User, error) {
					return model.User{ID: 1}, tc.regErr
				},
			}
			h := transport.NewHTTPHandler(m)
			rr := serve(h, http.MethodPost, "/api/v1/auth/register", tc.body)
			if rr.Code != tc.wantCode {
				t.Errorf("ожидался код %d, получен %d (тело: %s)", tc.wantCode, rr.Code, rr.Body.String())
			}
		})
	}
}

// --- withAuth: middleware авторизации ---------------------------------------

func TestWithAuth_RejectsInvalidToken(t *testing.T) {
	m := &mockService{
		getUserByTokenFn: func(string) (model.User, error) {
			return model.User{}, service.ErrUnauthorized
		},
	}
	h := transport.NewHTTPHandler(m)
	rr := serve(h, http.MethodGet, "/api/v1/users", "")
	if rr.Code != http.StatusUnauthorized {
		t.Errorf("недействительный токен: ожидался 401, получен %d", rr.Code)
	}
}

func TestWithAuth_AllowsValidToken(t *testing.T) {
	m := &mockService{}
	authMock(m)
	m.listUsersFn = func() []model.User {
		return []model.User{{ID: 1, Email: "a@e.com"}}
	}
	h := transport.NewHTTPHandler(m)
	rr := serve(h, http.MethodGet, "/api/v1/users", "")
	if rr.Code != http.StatusOK {
		t.Errorf("действительный токен: ожидался 200, получен %d", rr.Code)
	}
}

// --- handleTaskByID: отображение ошибок обновления на коды -------------------

func TestHandleUpdateTask_NotFoundMapping(t *testing.T) {
	m := &mockService{}
	authMock(m)
	m.updateTaskFn = func(int64, service.UpdateTaskInput) (model.Task, error) {
		return model.Task{}, store.ErrNotFound
	}
	h := transport.NewHTTPHandler(m)
	rr := serve(h, http.MethodPatch, "/api/v1/tasks/1", `{"status":"done"}`)
	if rr.Code != http.StatusNotFound {
		t.Errorf("несуществующая задача: ожидался 404, получен %d", rr.Code)
	}
}

func TestHandleUpdateTask_InvalidID(t *testing.T) {
	m := &mockService{}
	authMock(m)
	h := transport.NewHTTPHandler(m)
	rr := serve(h, http.MethodPatch, "/api/v1/tasks/abc", `{"status":"done"}`)
	if rr.Code != http.StatusBadRequest {
		t.Errorf("некорректный id: ожидался 400, получен %d", rr.Code)
	}
}

// --- метод не разрешён ------------------------------------------------------

func TestHandleRegister_MethodNotAllowed(t *testing.T) {
	m := &mockService{}
	h := transport.NewHTTPHandler(m)
	rr := serve(h, http.MethodGet, "/api/v1/auth/register", "")
	if rr.Code != http.StatusMethodNotAllowed {
		t.Errorf("GET на register: ожидался 405, получен %d", rr.Code)
	}
}
