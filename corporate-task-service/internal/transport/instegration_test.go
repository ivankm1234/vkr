package transport_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"corporate-task-service/internal/service"
	"corporate-task-service/internal/store"
	"corporate-task-service/internal/transport"
)

// Интеграционные тесты собирают полный контур приложения:
//   transport (HTTP) -> service (бизнес-логика) -> store (реальная SQLite).
// Запросы проходят через httptest.Server, то есть выполняется настоящий
// HTTP-обмен. Для изоляции каждый тест получает собственный файл БД во
// временном каталоге t.TempDir(), который автоматически удаляется после теста.

// newTestServer поднимает реальный стек на временной БД и возвращает
// готовый к запросам HTTP-сервер.
func newTestServer(t *testing.T) *httptest.Server {
	t.Helper()
	dsn := filepath.Join(t.TempDir(), "test.db")
	st, err := store.NewSQLiteStore(dsn)
	if err != nil {
		t.Fatalf("не удалось создать хранилище: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	svc := service.New(st, []byte("integration-test-secret"))
	srv := httptest.NewServer(transport.NewHTTPHandler(svc))
	t.Cleanup(srv.Close)
	return srv
}

// doJSON отправляет запрос с JSON-телом и опциональным Bearer-токеном,
// возвращает HTTP-статус и распарсенное тело ответа.
func doJSON(t *testing.T, srv *httptest.Server, method, path, token string, body any) (int, map[string]any) {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatalf("кодирование тела запроса: %v", err)
		}
	}
	req, err := http.NewRequest(method, srv.URL+path, &buf)
	if err != nil {
		t.Fatalf("создание запроса: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatalf("выполнение запроса: %v", err)
	}
	defer resp.Body.Close()

	var decoded map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&decoded)
	return resp.StatusCode, decoded
}

// registerAndLogin регистрирует пользователя и возвращает его id и токен.
func registerAndLogin(t *testing.T, srv *httptest.Server, email string) (int64, string) {
	t.Helper()
	status, _ := doJSON(t, srv, http.MethodPost, "/api/v1/auth/register", "", map[string]any{
		"name": "User", "email": email, "password": "secret123",
	})
	if status != http.StatusCreated {
		t.Fatalf("регистрация: ожидался 201, получен %d", status)
	}
	status, body := doJSON(t, srv, http.MethodPost, "/api/v1/auth/login", "", map[string]any{
		"email": email, "password": "secret123",
	})
	if status != http.StatusOK {
		t.Fatalf("вход: ожидался 200, получен %d", status)
	}
	token, _ := body["token"].(string)
	user, _ := body["user"].(map[string]any)
	id, _ := user["id"].(float64)
	if token == "" || id == 0 {
		t.Fatalf("вход не вернул токен/идентификатор: %+v", body)
	}
	return int64(id), token
}

// --- Сквозной позитивный сценарий ------------------------------------------

func TestIntegration_FullUserFlow(t *testing.T) {
	srv := newTestServer(t)

	// 1. Регистрация + вход.
	uid, token := registerAndLogin(t, srv, "flow@example.com")

	// 2. Создание задачи в авторизованном контексте.
	status, body := doJSON(t, srv, http.MethodPost, "/api/v1/tasks", token, map[string]any{
		"title": "Подготовить отчёт", "assigneeId": uid, "priority": "high",
	})
	if status != http.StatusCreated {
		t.Fatalf("создание задачи: ожидался 201, получен %d (%v)", status, body)
	}
	taskID, _ := body["id"].(float64)
	if taskID == 0 {
		t.Fatalf("создание задачи не вернуло id: %v", body)
	}

	// 3. Получение списка задач (маршрут защищён авторизацией).
	status, _ = doJSONList(t, srv, "/api/v1/tasks?status=todo", token)
	if status != http.StatusOK {
		t.Fatalf("список задач: ожидался 200, получен %d", status)
	}

	// 4. Перевод задачи в статус in_progress.
	status, body = doJSON(t, srv, http.MethodPatch, "/api/v1/tasks/"+itoa(int64(taskID)), token, map[string]any{
		"status": "in_progress",
	})
	if status != http.StatusOK {
		t.Fatalf("обновление задачи: ожидался 200, получен %d (%v)", status, body)
	}
	if body["status"] != "in_progress" {
		t.Errorf("статус не обновился, получено %v", body["status"])
	}

	// 5. Проверка аналитики: 1 задача, из них 1 in_progress.
	status, body = doJSONList(t, srv, "/api/v1/analytics/overview", token)
	if status != http.StatusOK {
		t.Fatalf("аналитика: ожидался 200, получен %d", status)
	}
	if got := body["totalTasks"]; got != float64(1) {
		t.Errorf("totalTasks: ожидалось 1, получено %v", got)
	}
	if got := body["inProgressTasks"]; got != float64(1) {
		t.Errorf("inProgressTasks: ожидалось 1, получено %v", got)
	}
}

// --- Негативные сценарии авторизации ---------------------------------------

func TestIntegration_ProtectedRouteWithoutToken(t *testing.T) {
	srv := newTestServer(t)
	status, body := doJSON(t, srv, http.MethodGet, "/api/v1/users", "", nil)
	if status != http.StatusUnauthorized {
		t.Fatalf("ожидался 401 без токена, получен %d", status)
	}
	if body["error"] == nil {
		t.Error("ответ об ошибке должен содержать поле error")
	}
}

func TestIntegration_InvalidToken(t *testing.T) {
	srv := newTestServer(t)
	status, _ := doJSON(t, srv, http.MethodPatch, "/api/v1/tasks/1", "invalid.token.value", map[string]any{
		"status": "done",
	})
	if status != http.StatusUnauthorized {
		t.Fatalf("ожидался 401 с недействительным токеном, получен %d", status)
	}
}

// --- Негативные сценарии регистрации/валидации -----------------------------

func TestIntegration_RegisterDuplicateEmail(t *testing.T) {
	srv := newTestServer(t)
	registerAndLogin(t, srv, "dup@example.com")
	status, _ := doJSON(t, srv, http.MethodPost, "/api/v1/auth/register", "", map[string]any{
		"name": "Второй", "email": "dup@example.com", "password": "secret123",
	})
	if status != http.StatusConflict {
		t.Fatalf("повторная регистрация: ожидался 409, получен %d", status)
	}
}

func TestIntegration_RegisterValidationError(t *testing.T) {
	srv := newTestServer(t)
	status, _ := doJSON(t, srv, http.MethodPost, "/api/v1/auth/register", "", map[string]any{
		"name": "", "email": "bad@example.com", "password": "123",
	})
	if status != http.StatusBadRequest {
		t.Fatalf("невалидные данные: ожидался 400, получен %d", status)
	}
}

func TestIntegration_RegisterInvalidJSON(t *testing.T) {
	srv := newTestServer(t)
	req, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/v1/auth/register", bytes.NewBufferString("{ broken json"))
	req.Header.Set("Content-Type", "application/json")
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatalf("запрос: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("битый JSON: ожидался 400, получен %d", resp.StatusCode)
	}
}

func TestIntegration_LoginWrongPassword(t *testing.T) {
	srv := newTestServer(t)
	registerAndLogin(t, srv, "auth@example.com")
	status, _ := doJSON(t, srv, http.MethodPost, "/api/v1/auth/login", "", map[string]any{
		"email": "auth@example.com", "password": "wrong-password",
	})
	if status != http.StatusUnauthorized {
		t.Fatalf("неверный пароль: ожидался 401, получен %d", status)
	}
}

// --- Прочие негативные сценарии --------------------------------------------

func TestIntegration_CreateTaskNonexistentAssignee(t *testing.T) {
	srv := newTestServer(t)
	_, token := registerAndLogin(t, srv, "assignee-check@example.com")
	status, _ := doJSON(t, srv, http.MethodPost, "/api/v1/tasks", token, map[string]any{
		"title": "Задача", "assigneeId": 9999,
	})
	if status != http.StatusBadRequest {
		t.Fatalf("несуществующий исполнитель: ожидался 400, получен %d", status)
	}
}

func TestIntegration_UpdateNonexistentTask(t *testing.T) {
	srv := newTestServer(t)
	_, token := registerAndLogin(t, srv, "upd@example.com")
	status, _ := doJSON(t, srv, http.MethodPatch, "/api/v1/tasks/9999", token, map[string]any{
		"status": "done",
	})
	if status != http.StatusNotFound {
		t.Fatalf("несуществующая задача: ожидался 404, получен %d", status)
	}
}

func TestIntegration_InvalidTaskID(t *testing.T) {
	srv := newTestServer(t)
	_, token := registerAndLogin(t, srv, "badid@example.com")
	status, _ := doJSON(t, srv, http.MethodPatch, "/api/v1/tasks/abc", token, map[string]any{
		"status": "done",
	})
	if status != http.StatusBadRequest {
		t.Fatalf("некорректный id задачи: ожидался 400, получен %d", status)
	}
}

func TestIntegration_MethodNotAllowed(t *testing.T) {
	srv := newTestServer(t)
	status, _ := doJSON(t, srv, http.MethodDelete, "/api/v1/auth/register", "", nil)
	if status != http.StatusMethodNotAllowed {
		t.Fatalf("неподдерживаемый метод: ожидался 405, получен %d", status)
	}
}

func TestIntegration_HealthCheck(t *testing.T) {
	srv := newTestServer(t)
	resp, err := srv.Client().Get(srv.URL + "/healthz")
	if err != nil {
		t.Fatalf("healthz: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("healthz: ожидался 200, получен %d", resp.StatusCode)
	}
}

// --- Вспомогательные функции -----------------------------------------------

// doJSONList выполняет GET с токеном и декодирует ответ как объект.
func doJSONList(t *testing.T, srv *httptest.Server, path, token string) (int, map[string]any) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodGet, srv.URL+path, nil)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatalf("GET %s: %v", path, err)
	}
	defer resp.Body.Close()
	var obj map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&obj)
	return resp.StatusCode, obj
}

func itoa(v int64) string {
	const digits = "0123456789"
	if v == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for v > 0 {
		i--
		b[i] = digits[v%10]
		v /= 10
	}
	return string(b[i:])
}
