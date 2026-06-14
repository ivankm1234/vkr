package store

import (
	"errors"
	"path/filepath"
	"testing"
	"time"

	"corporate-task-service/internal/model"
)

// Тесты пакета store проверяют слой хранения напрямую, против настоящего
// движка SQLite (драйвер modernc.org/sqlite, работающий в процессе). Каждый
// тест получает собственный файл базы данных во временном каталоге t.TempDir(),
// который автоматически удаляется по завершении, что обеспечивает изоляцию и
// детерминированность. Мокировать БД здесь нецелесообразно: цель проверки —
// убедиться, что реальные SQL-запросы, ограничения и сканирование строк
// работают корректно.

// newTestStore открывает изолированное хранилище на временном файле.
func newTestStore(t *testing.T) *SQLiteStore {
	t.Helper()
	dsn := filepath.Join(t.TempDir(), "store_test.db")
	st, err := NewSQLiteStore(dsn)
	if err != nil {
		t.Fatalf("не удалось открыть хранилище: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

func makeUser(email string) model.User {
	return model.User{
		Name:         "Test User",
		Email:        email,
		Role:         model.RoleUser,
		PasswordHash: "hash",
	}
}

// --- Пользователи -----------------------------------------------------------

func TestSQLiteStore_UserRoundTrip(t *testing.T) {
	st := newTestStore(t)

	created, err := st.CreateUser(makeUser("user@example.com"))
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	if created.ID == 0 {
		t.Fatal("CreateUser должен присвоить ненулевой идентификатор")
	}
	if created.CreatedAt.IsZero() {
		t.Error("CreateUser должен заполнить CreatedAt")
	}

	byID, err := st.GetUserByID(created.ID)
	if err != nil {
		t.Fatalf("GetUserByID: %v", err)
	}
	if byID.Email != "user@example.com" || byID.Role != model.RoleUser {
		t.Errorf("прочитан некорректный пользователь: %+v", byID)
	}

	byEmail, err := st.GetUserByEmail("user@example.com")
	if err != nil {
		t.Fatalf("GetUserByEmail: %v", err)
	}
	if byEmail.ID != created.ID {
		t.Errorf("GetUserByEmail вернул другой идентификатор: %d != %d", byEmail.ID, created.ID)
	}
}

func TestSQLiteStore_GetUserNotFound(t *testing.T) {
	st := newTestStore(t)

	if _, err := st.GetUserByID(404); !errors.Is(err, ErrNotFound) {
		t.Errorf("GetUserByID: ожидалась ErrNotFound, получено %v", err)
	}
	if _, err := st.GetUserByEmail("nobody@example.com"); !errors.Is(err, ErrNotFound) {
		t.Errorf("GetUserByEmail: ожидалась ErrNotFound, получено %v", err)
	}
}

func TestSQLiteStore_UniqueEmailConstraint(t *testing.T) {
	st := newTestStore(t)

	if _, err := st.CreateUser(makeUser("dup@example.com")); err != nil {
		t.Fatalf("первая вставка не должна давать ошибку: %v", err)
	}
	// Повторная вставка с тем же e-mail должна нарушить ограничение UNIQUE.
	if _, err := st.CreateUser(makeUser("dup@example.com")); err == nil {
		t.Error("ожидалась ошибка нарушения уникальности e-mail, получено nil")
	}
}

func TestSQLiteStore_ListUsers(t *testing.T) {
	st := newTestStore(t)
	_, _ = st.CreateUser(makeUser("u1@example.com"))
	_, _ = st.CreateUser(makeUser("u2@example.com"))

	users, err := st.ListUsers()
	if err != nil {
		t.Fatalf("ListUsers: %v", err)
	}
	if len(users) != 2 {
		t.Errorf("ожидалось 2 пользователя, получено %d", len(users))
	}
}

// --- Сессии -----------------------------------------------------------------

func TestSQLiteStore_Sessions(t *testing.T) {
	st := newTestStore(t)
	u, _ := st.CreateUser(makeUser("session@example.com"))

	if err := st.SaveSession("token-123", u.ID); err != nil {
		t.Fatalf("SaveSession: %v", err)
	}
	got, err := st.GetSessionUserID("token-123")
	if err != nil {
		t.Fatalf("GetSessionUserID: %v", err)
	}
	if got != u.ID {
		t.Errorf("ожидался userID %d, получен %d", u.ID, got)
	}

	if _, err := st.GetSessionUserID("missing-token"); !errors.Is(err, ErrNotFound) {
		t.Errorf("несуществующая сессия: ожидалась ErrNotFound, получено %v", err)
	}
}

// --- Задачи -----------------------------------------------------------------

func makeTask(assigneeID, creatorID int64, due *time.Time) model.Task {
	return model.Task{
		Title:       "Task",
		Description: "desc",
		Status:      model.TaskTodo,
		Priority:    model.PriorityMedium,
		AssigneeID:  assigneeID,
		CreatedByID: creatorID,
		DueDate:     due,
	}
}

func TestSQLiteStore_TaskRoundTrip_NoDueDate(t *testing.T) {
	st := newTestStore(t)
	u, _ := st.CreateUser(makeUser("owner@example.com"))

	created, err := st.CreateTask(makeTask(u.ID, u.ID, nil))
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	if created.ID == 0 {
		t.Fatal("CreateTask должен присвоить идентификатор")
	}

	got, err := st.GetTaskByID(created.ID)
	if err != nil {
		t.Fatalf("GetTaskByID: %v", err)
	}
	if got.Title != "Task" || got.Status != model.TaskTodo {
		t.Errorf("прочитана некорректная задача: %+v", got)
	}
	// due_date был NULL — должен прочитаться как nil.
	if got.DueDate != nil {
		t.Errorf("ожидался nil DueDate для задачи без срока, получено %v", got.DueDate)
	}
}

func TestSQLiteStore_TaskRoundTrip_WithDueDate(t *testing.T) {
	st := newTestStore(t)
	u, _ := st.CreateUser(makeUser("owner2@example.com"))

	due := time.Date(2030, 1, 2, 15, 4, 5, 0, time.UTC)
	created, err := st.CreateTask(makeTask(u.ID, u.ID, &due))
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}

	got, err := st.GetTaskByID(created.ID)
	if err != nil {
		t.Fatalf("GetTaskByID: %v", err)
	}
	if got.DueDate == nil {
		t.Fatal("ожидался ненулевой DueDate")
	}
	if !got.DueDate.Equal(due) {
		t.Errorf("срок задачи прочитан неверно: ожидалось %v, получено %v", due, *got.DueDate)
	}
}

func TestSQLiteStore_GetTaskNotFound(t *testing.T) {
	st := newTestStore(t)
	if _, err := st.GetTaskByID(404); !errors.Is(err, ErrNotFound) {
		t.Errorf("ожидалась ErrNotFound, получено %v", err)
	}
}

func TestSQLiteStore_ListTasks(t *testing.T) {
	st := newTestStore(t)
	u, _ := st.CreateUser(makeUser("list@example.com"))
	_, _ = st.CreateTask(makeTask(u.ID, u.ID, nil))
	_, _ = st.CreateTask(makeTask(u.ID, u.ID, nil))

	tasks, err := st.ListTasks()
	if err != nil {
		t.Fatalf("ListTasks: %v", err)
	}
	if len(tasks) != 2 {
		t.Errorf("ожидалось 2 задачи, получено %d", len(tasks))
	}
}

func TestSQLiteStore_UpdateTask(t *testing.T) {
	st := newTestStore(t)
	u, _ := st.CreateUser(makeUser("upd@example.com"))
	task, _ := st.CreateTask(makeTask(u.ID, u.ID, nil))

	task.Title = "Обновлённый заголовок"
	task.Status = model.TaskDone
	if err := st.UpdateTask(task); err != nil {
		t.Fatalf("UpdateTask: %v", err)
	}

	got, _ := st.GetTaskByID(task.ID)
	if got.Title != "Обновлённый заголовок" || got.Status != model.TaskDone {
		t.Errorf("обновление не сохранилось: %+v", got)
	}
}

func TestSQLiteStore_UpdateTaskNotFound(t *testing.T) {
	st := newTestStore(t)
	ghost := makeTask(1, 1, nil)
	ghost.ID = 9999
	if err := st.UpdateTask(ghost); !errors.Is(err, ErrNotFound) {
		t.Errorf("обновление несуществующей задачи: ожидалась ErrNotFound, получено %v", err)
	}
}
