package service

import (
	"errors"
	"testing"
	"time"

	"corporate-task-service/internal/model"
)

// --- Мок-хранилище (test double) -------------------------------------------
//
// fakeStore реализует интерфейс service.Store целиком в памяти и НЕ обращается
// к реальной базе данных. Благодаря этому модульные тесты проверяют бизнес-
// логику сервисного слоя в изоляции: результат теста зависит только от кода
// пакета service, а не от поведения SQLite, файловой системы или сети.
var errNotFound = errors.New("not found")

type fakeStore struct {
	users    map[int64]model.User
	sessions map[string]int64
	tasks    map[int64]model.Task
	nextUser int64
	nextTask int64

	// Управляемое внедрение сбоя для проверки обработки ошибок хранилища.
	failCreateUser bool
}

func newFakeStore() *fakeStore {
	return &fakeStore{
		users:    make(map[int64]model.User),
		sessions: make(map[string]int64),
		tasks:    make(map[int64]model.Task),
	}
}

func (f *fakeStore) CreateUser(u model.User) (model.User, error) {
	if f.failCreateUser {
		return model.User{}, errors.New("store failure")
	}
	f.nextUser++
	u.ID = f.nextUser
	u.CreatedAt = time.Now()
	f.users[u.ID] = u
	return u, nil
}

func (f *fakeStore) GetUserByEmail(email string) (model.User, error) {
	for _, u := range f.users {
		if u.Email == email {
			return u, nil
		}
	}
	return model.User{}, errNotFound
}

func (f *fakeStore) GetUserByID(id int64) (model.User, error) {
	u, ok := f.users[id]
	if !ok {
		return model.User{}, errNotFound
	}
	return u, nil
}

func (f *fakeStore) ListUsers() ([]model.User, error) {
	out := make([]model.User, 0, len(f.users))
	for _, u := range f.users {
		out = append(out, u)
	}
	return out, nil
}

func (f *fakeStore) SaveSession(token string, userID int64) error {
	f.sessions[token] = userID
	return nil
}

func (f *fakeStore) GetSessionUserID(token string) (int64, error) {
	id, ok := f.sessions[token]
	if !ok {
		return 0, errNotFound
	}
	return id, nil
}

func (f *fakeStore) CreateTask(t model.Task) (model.Task, error) {
	f.nextTask++
	t.ID = f.nextTask
	now := time.Now()
	t.CreatedAt = now
	t.UpdatedAt = now
	f.tasks[t.ID] = t
	return t, nil
}

func (f *fakeStore) ListTasks() ([]model.Task, error) {
	out := make([]model.Task, 0, len(f.tasks))
	for _, t := range f.tasks {
		out = append(out, t)
	}
	return out, nil
}

func (f *fakeStore) GetTaskByID(id int64) (model.Task, error) {
	t, ok := f.tasks[id]
	if !ok {
		return model.Task{}, errNotFound
	}
	return t, nil
}

func (f *fakeStore) UpdateTask(t model.Task) error {
	if _, ok := f.tasks[t.ID]; !ok {
		return errNotFound
	}
	f.tasks[t.ID] = t
	return nil
}

// newTestService собирает сервис поверх мок-хранилища с фиксированным
// секретным ключом — детерминированное окружение для всех тестов.
func newTestService() (*Service, *fakeStore) {
	st := newFakeStore()
	return New(st, []byte("test-secret-key")), st
}

// seedUser — вспомогательная регистрация пользователя для тестов задач.
func seedUser(t *testing.T, s *Service, email string) model.User {
	t.Helper()
	u, err := s.Register(RegisterInput{
		Name:     "User",
		Email:    email,
		Password: "secret123",
	})
	if err != nil {
		t.Fatalf("seedUser: неожиданная ошибка регистрации: %v", err)
	}
	return u
}

// --- Register ---------------------------------------------------------------

func TestRegister(t *testing.T) {
	tests := []struct {
		name     string
		input    RegisterInput
		wantErr  error
		wantRole model.Role
	}{
		{
			name:     "валидные данные, роль по умолчанию",
			input:    RegisterInput{Name: "Иван", Email: "ivan@example.com", Password: "secret123"},
			wantErr:  nil,
			wantRole: model.RoleUser,
		},
		{
			name:     "явно заданная роль сохраняется",
			input:    RegisterInput{Name: "Админ", Email: "admin@example.com", Password: "secret123", Role: model.RoleAdmin},
			wantErr:  nil,
			wantRole: model.RoleAdmin,
		},
		{
			name:    "пустое имя — ошибка валидации",
			input:   RegisterInput{Name: "  ", Email: "a@example.com", Password: "secret123"},
			wantErr: ErrValidation,
		},
		{
			name:    "слишком короткий пароль — ошибка валидации",
			input:   RegisterInput{Name: "Иван", Email: "b@example.com", Password: "123"},
			wantErr: ErrValidation,
		},
		{
			name:    "пустой email — ошибка валидации",
			input:   RegisterInput{Name: "Иван", Email: "   ", Password: "secret123"},
			wantErr: ErrValidation,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s, _ := newTestService()
			got, err := s.Register(tc.input)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("ожидалась ошибка %v, получено %v", tc.wantErr, err)
			}
			if tc.wantErr != nil {
				return
			}
			if got.ID == 0 {
				t.Errorf("ожидался назначенный идентификатор пользователя, получен 0")
			}
			if got.Role != tc.wantRole {
				t.Errorf("ожидалась роль %q, получена %q", tc.wantRole, got.Role)
			}
			if got.PasswordHash == tc.input.Password || got.PasswordHash == "" {
				t.Errorf("пароль должен храниться в виде хеша, а не в открытом виде")
			}
		})
	}
}

func TestRegister_NormalizesEmail(t *testing.T) {
	s, _ := newTestService()
	got, err := s.Register(RegisterInput{Name: "Иван", Email: "  IVAN@Example.COM ", Password: "secret123"})
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
	if got.Email != "ivan@example.com" {
		t.Errorf("email должен приводиться к нижнему регистру и обрезаться, получено %q", got.Email)
	}
}

func TestRegister_DuplicateEmail(t *testing.T) {
	s, _ := newTestService()
	seedUser(t, s, "dup@example.com")
	_, err := s.Register(RegisterInput{Name: "Второй", Email: "dup@example.com", Password: "secret123"})
	if !errors.Is(err, ErrEmailAlreadyUsed) {
		t.Fatalf("ожидалась ErrEmailAlreadyUsed, получено %v", err)
	}
}

func TestRegister_StorePropagatesError(t *testing.T) {
	s, st := newTestService()
	st.failCreateUser = true
	_, err := s.Register(RegisterInput{Name: "Иван", Email: "x@example.com", Password: "secret123"})
	if err == nil {
		t.Fatal("ожидалась ошибка хранилища, получено nil")
	}
}

// --- Login ------------------------------------------------------------------

func TestLogin(t *testing.T) {
	s, _ := newTestService()
	seedUser(t, s, "login@example.com")

	t.Run("успешный вход выдаёт токен", func(t *testing.T) {
		token, u, err := s.Login(LoginInput{Email: "login@example.com", Password: "secret123"})
		if err != nil {
			t.Fatalf("неожиданная ошибка: %v", err)
		}
		if token == "" {
			t.Error("ожидался непустой токен")
		}
		if u.Email != "login@example.com" {
			t.Errorf("вернулся не тот пользователь: %q", u.Email)
		}
	})

	t.Run("несуществующий email", func(t *testing.T) {
		_, _, err := s.Login(LoginInput{Email: "nobody@example.com", Password: "secret123"})
		if !errors.Is(err, ErrInvalidCredentials) {
			t.Fatalf("ожидалась ErrInvalidCredentials, получено %v", err)
		}
	})

	t.Run("неверный пароль", func(t *testing.T) {
		_, _, err := s.Login(LoginInput{Email: "login@example.com", Password: "wrong-pass"})
		if !errors.Is(err, ErrInvalidCredentials) {
			t.Fatalf("ожидалась ErrInvalidCredentials, получено %v", err)
		}
	})
}

// --- GetUserByToken ---------------------------------------------------------

func TestGetUserByToken(t *testing.T) {
	s, _ := newTestService()
	seedUser(t, s, "session@example.com")
	token, _, err := s.Login(LoginInput{Email: "session@example.com", Password: "secret123"})
	if err != nil {
		t.Fatalf("вход не выполнен: %v", err)
	}

	t.Run("валидный токен возвращает пользователя", func(t *testing.T) {
		u, err := s.GetUserByToken(token)
		if err != nil {
			t.Fatalf("неожиданная ошибка: %v", err)
		}
		if u.Email != "session@example.com" {
			t.Errorf("вернулся не тот пользователь: %q", u.Email)
		}
	})

	t.Run("пустой токен — unauthorized", func(t *testing.T) {
		if _, err := s.GetUserByToken(""); !errors.Is(err, ErrUnauthorized) {
			t.Fatalf("ожидалась ErrUnauthorized, получено %v", err)
		}
	})

	t.Run("неизвестный токен — unauthorized", func(t *testing.T) {
		if _, err := s.GetUserByToken("fake.token.value"); !errors.Is(err, ErrUnauthorized) {
			t.Fatalf("ожидалась ErrUnauthorized, получено %v", err)
		}
	})
}

// --- CreateTask -------------------------------------------------------------

func TestCreateTask(t *testing.T) {
	s, _ := newTestService()
	actor := seedUser(t, s, "actor@example.com")
	assignee := seedUser(t, s, "assignee@example.com")

	t.Run("успешное создание со статусом todo и приоритетом по умолчанию", func(t *testing.T) {
		task, err := s.CreateTask(actor, CreateTaskInput{Title: "Задача 1", AssigneeID: assignee.ID})
		if err != nil {
			t.Fatalf("неожиданная ошибка: %v", err)
		}
		if task.Status != model.TaskTodo {
			t.Errorf("новая задача должна иметь статус todo, получено %q", task.Status)
		}
		if task.Priority != model.PriorityMedium {
			t.Errorf("приоритет по умолчанию должен быть medium, получено %q", task.Priority)
		}
		if task.CreatedByID != actor.ID {
			t.Errorf("автор задачи должен совпадать с actor, получено %d", task.CreatedByID)
		}
	})

	t.Run("пустой заголовок — ошибка валидации", func(t *testing.T) {
		_, err := s.CreateTask(actor, CreateTaskInput{Title: "  ", AssigneeID: assignee.ID})
		if !errors.Is(err, ErrValidation) {
			t.Fatalf("ожидалась ErrValidation, получено %v", err)
		}
	})

	t.Run("несуществующий исполнитель — ошибка валидации", func(t *testing.T) {
		_, err := s.CreateTask(actor, CreateTaskInput{Title: "Задача", AssigneeID: 9999})
		if !errors.Is(err, ErrValidation) {
			t.Fatalf("ожидалась ErrValidation, получено %v", err)
		}
	})

	t.Run("некорректный идентификатор исполнителя — ошибка валидации", func(t *testing.T) {
		_, err := s.CreateTask(actor, CreateTaskInput{Title: "Задача", AssigneeID: 0})
		if !errors.Is(err, ErrValidation) {
			t.Fatalf("ожидалась ErrValidation, получено %v", err)
		}
	})
}

// --- ListTasks (фильтрация) -------------------------------------------------

func TestListTasks_Filtering(t *testing.T) {
	s, _ := newTestService()
	actor := seedUser(t, s, "owner@example.com")
	a1 := seedUser(t, s, "a1@example.com")
	a2 := seedUser(t, s, "a2@example.com")

	t1, _ := s.CreateTask(actor, CreateTaskInput{Title: "T1", AssigneeID: a1.ID})
	_, _ = s.CreateTask(actor, CreateTaskInput{Title: "T2", AssigneeID: a2.ID})

	// Переведём первую задачу в статус done.
	done := model.TaskDone
	if _, err := s.UpdateTask(t1.ID, UpdateTaskInput{Status: &done}); err != nil {
		t.Fatalf("обновление статуса не выполнено: %v", err)
	}

	t.Run("без фильтров возвращаются все задачи", func(t *testing.T) {
		if got := s.ListTasks("", 0); len(got) != 2 {
			t.Errorf("ожидалось 2 задачи, получено %d", len(got))
		}
	})

	t.Run("фильтр по статусу", func(t *testing.T) {
		got := s.ListTasks("done", 0)
		if len(got) != 1 || got[0].Status != model.TaskDone {
			t.Errorf("ожидалась 1 задача со статусом done, получено %+v", got)
		}
	})

	t.Run("фильтр по исполнителю", func(t *testing.T) {
		got := s.ListTasks("", a2.ID)
		if len(got) != 1 || got[0].AssigneeID != a2.ID {
			t.Errorf("ожидалась 1 задача исполнителя a2, получено %+v", got)
		}
	})
}

// --- UpdateTask -------------------------------------------------------------

func TestUpdateTask(t *testing.T) {
	s, _ := newTestService()
	actor := seedUser(t, s, "u-actor@example.com")
	assignee := seedUser(t, s, "u-assignee@example.com")
	task, _ := s.CreateTask(actor, CreateTaskInput{Title: "Исходный", AssigneeID: assignee.ID})

	t.Run("изменение статуса", func(t *testing.T) {
		st := model.TaskInProgress
		got, err := s.UpdateTask(task.ID, UpdateTaskInput{Status: &st})
		if err != nil {
			t.Fatalf("неожиданная ошибка: %v", err)
		}
		if got.Status != model.TaskInProgress {
			t.Errorf("ожидался статус in_progress, получено %q", got.Status)
		}
	})

	t.Run("пустой заголовок при обновлении — ошибка валидации", func(t *testing.T) {
		empty := "   "
		_, err := s.UpdateTask(task.ID, UpdateTaskInput{Title: &empty})
		if !errors.Is(err, ErrValidation) {
			t.Fatalf("ожидалась ErrValidation, получено %v", err)
		}
	})

	t.Run("несуществующий исполнитель — ошибка валидации", func(t *testing.T) {
		bad := int64(9999)
		_, err := s.UpdateTask(task.ID, UpdateTaskInput{AssigneeID: &bad})
		if !errors.Is(err, ErrValidation) {
			t.Fatalf("ожидалась ErrValidation, получено %v", err)
		}
	})

	t.Run("несуществующая задача", func(t *testing.T) {
		st := model.TaskDone
		_, err := s.UpdateTask(9999, UpdateTaskInput{Status: &st})
		if err == nil {
			t.Fatal("ожидалась ошибка для несуществующей задачи, получено nil")
		}
	})
}

// --- AnalyticsOverview (корректность агрегации) -----------------------------

func TestAnalyticsOverview(t *testing.T) {
	s, _ := newTestService()
	actor := seedUser(t, s, "an-actor@example.com")
	assignee := seedUser(t, s, "an-assignee@example.com")

	// 3 задачи: одну переведём в in_progress, одну — в done, одна останется todo.
	t1, _ := s.CreateTask(actor, CreateTaskInput{Title: "A", AssigneeID: assignee.ID})
	t2, _ := s.CreateTask(actor, CreateTaskInput{Title: "B", AssigneeID: assignee.ID})
	_, _ = s.CreateTask(actor, CreateTaskInput{Title: "C", AssigneeID: assignee.ID})

	inProgress := model.TaskInProgress
	done := model.TaskDone
	_, _ = s.UpdateTask(t1.ID, UpdateTaskInput{Status: &inProgress})
	_, _ = s.UpdateTask(t2.ID, UpdateTaskInput{Status: &done})

	got := s.AnalyticsOverview()
	want := model.AnalyticsOverview{TotalTasks: 3, TodoTasks: 1, InProgressTasks: 1, DoneTasks: 1}
	if got != want {
		t.Errorf("аналитика посчитана неверно: получено %+v, ожидалось %+v", got, want)
	}
}

// --- hashPassword (детерминированность) -------------------------------------

func TestListUsers(t *testing.T) {
	s, _ := newTestService()
	seedUser(t, s, "a@example.com")
	seedUser(t, s, "b@example.com")
	if got := s.ListUsers(); len(got) != 2 {
		t.Errorf("ожидалось 2 пользователя, получено %d", len(got))
	}
}

func TestHashPassword_IsDeterministicAndNotPlaintext(t *testing.T) {
	h1 := hashPassword("secret123")
	h2 := hashPassword("secret123")
	if h1 != h2 {
		t.Error("хеш одного и того же пароля должен совпадать")
	}
	if h1 == "secret123" {
		t.Error("хеш не должен совпадать с открытым паролем")
	}
	if hashPassword("secret123") == hashPassword("other-pass") {
		t.Error("разные пароли должны давать разные хеши")
	}
}
