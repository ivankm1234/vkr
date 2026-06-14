package store

import (
	"database/sql"
	"errors"
	"time"

	"corporate-task-service/internal/model"

	_ "modernc.org/sqlite"
)

type SQLiteStore struct {
	db *sql.DB
}

func NewSQLiteStore(dsn string) (*SQLiteStore, error) {
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}

	st := &SQLiteStore{db: db}
	if err := st.initSchema(); err != nil {
		_ = db.Close()
		return nil, err
	}
	return st, nil
}

func (s *SQLiteStore) Close() error {
	return s.db.Close()
}

func (s *SQLiteStore) initSchema() error {
	queries := []string{
		`PRAGMA foreign_keys = ON;`,
		`CREATE TABLE IF NOT EXISTS users (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			name TEXT NOT NULL,
			email TEXT NOT NULL UNIQUE,
			role TEXT NOT NULL,
			password_hash TEXT NOT NULL,
			created_at TEXT NOT NULL
		);`,
		`CREATE TABLE IF NOT EXISTS sessions (
			token TEXT PRIMARY KEY,
			user_id INTEGER NOT NULL,
			created_at TEXT NOT NULL,
			FOREIGN KEY(user_id) REFERENCES users(id)
		);`,
		`CREATE TABLE IF NOT EXISTS tasks (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			title TEXT NOT NULL,
			description TEXT NOT NULL,
			status TEXT NOT NULL,
			priority TEXT NOT NULL,
			assignee_id INTEGER NOT NULL,
			created_by_id INTEGER NOT NULL,
			due_date TEXT NULL,
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL,
			FOREIGN KEY(assignee_id) REFERENCES users(id),
			FOREIGN KEY(created_by_id) REFERENCES users(id)
		);`,
		`CREATE INDEX IF NOT EXISTS idx_tasks_assignee_id ON tasks(assignee_id);`,
		`CREATE INDEX IF NOT EXISTS idx_tasks_created_by_id ON tasks(created_by_id);`,
	}
	for _, q := range queries {
		if _, err := s.db.Exec(q); err != nil {
			return err
		}
	}
	return nil
}

func (s *SQLiteStore) CreateUser(u model.User) (model.User, error) {
	now := time.Now().UTC()
	res, err := s.db.Exec(
		`INSERT INTO users (name, email, role, password_hash, created_at) VALUES (?, ?, ?, ?, ?)`,
		u.Name, u.Email, string(u.Role), u.PasswordHash, now.Format(time.RFC3339Nano),
	)
	if err != nil {
		return model.User{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return model.User{}, err
	}
	u.ID = id
	u.CreatedAt = now
	return u, nil
}

func (s *SQLiteStore) GetUserByEmail(email string) (model.User, error) {
	row := s.db.QueryRow(`SELECT id, name, email, role, password_hash, created_at FROM users WHERE email = ?`, email)
	return scanUser(row)
}

func (s *SQLiteStore) GetUserByID(id int64) (model.User, error) {
	row := s.db.QueryRow(`SELECT id, name, email, role, password_hash, created_at FROM users WHERE id = ?`, id)
	return scanUser(row)
}

func (s *SQLiteStore) ListUsers() ([]model.User, error) {
	rows, err := s.db.Query(`SELECT id, name, email, role, password_hash, created_at FROM users ORDER BY id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]model.User, 0)
	for rows.Next() {
		var u model.User
		var role, createdAt string
		if err := rows.Scan(&u.ID, &u.Name, &u.Email, &role, &u.PasswordHash, &createdAt); err != nil {
			return nil, err
		}
		u.Role = model.Role(role)
		u.CreatedAt = parseTS(createdAt)
		out = append(out, u)
	}
	return out, rows.Err()
}

func (s *SQLiteStore) SaveSession(token string, userID int64) error {
	_, err := s.db.Exec(
		`INSERT OR REPLACE INTO sessions (token, user_id, created_at) VALUES (?, ?, ?)`,
		token, userID, time.Now().UTC().Format(time.RFC3339Nano),
	)
	return err
}

var ErrNotFound = errors.New("not found")

func (s *SQLiteStore) GetSessionUserID(token string) (int64, error) {
	var userID int64
	err := s.db.QueryRow(`SELECT user_id FROM sessions WHERE token = ?`, token).Scan(&userID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return 0, ErrNotFound
		}
		return 0, err
	}
	return userID, nil
}

func (s *SQLiteStore) CreateTask(t model.Task) (model.Task, error) {
	now := time.Now().UTC()
	var dueDate any
	if t.DueDate != nil {
		dueDate = t.DueDate.UTC().Format(time.RFC3339Nano)
	}
	res, err := s.db.Exec(
		`INSERT INTO tasks (title, description, status, priority, assignee_id, created_by_id, due_date, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		t.Title, t.Description, string(t.Status), string(t.Priority), t.AssigneeID, t.CreatedByID, dueDate, now.Format(time.RFC3339Nano), now.Format(time.RFC3339Nano),
	)
	if err != nil {
		return model.Task{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return model.Task{}, err
	}
	t.ID = id
	t.CreatedAt = now
	t.UpdatedAt = now
	return t, nil
}

func (s *SQLiteStore) ListTasks() ([]model.Task, error) {
	rows, err := s.db.Query(`SELECT id, title, description, status, priority, assignee_id, created_by_id, due_date, created_at, updated_at FROM tasks ORDER BY id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]model.Task, 0)
	for rows.Next() {
		task, err := scanTaskRows(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, task)
	}
	return out, rows.Err()
}

func (s *SQLiteStore) GetTaskByID(id int64) (model.Task, error) {
	row := s.db.QueryRow(`SELECT id, title, description, status, priority, assignee_id, created_by_id, due_date, created_at, updated_at FROM tasks WHERE id = ?`, id)
	task, err := scanTask(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return model.Task{}, ErrNotFound
		}
		return model.Task{}, err
	}
	return task, nil
}

func (s *SQLiteStore) UpdateTask(t model.Task) error {
	now := time.Now().UTC()
	var dueDate any
	if t.DueDate != nil {
		dueDate = t.DueDate.UTC().Format(time.RFC3339Nano)
	}
	res, err := s.db.Exec(
		`UPDATE tasks
		 SET title = ?, description = ?, status = ?, priority = ?, assignee_id = ?, due_date = ?, updated_at = ?
		 WHERE id = ?`,
		t.Title, t.Description, string(t.Status), string(t.Priority), t.AssigneeID, dueDate, now.Format(time.RFC3339Nano), t.ID,
	)
	if err != nil {
		return err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return ErrNotFound
	}
	return nil
}

func scanUser(row *sql.Row) (model.User, error) {
	var u model.User
	var role, createdAt string
	err := row.Scan(&u.ID, &u.Name, &u.Email, &role, &u.PasswordHash, &createdAt)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return model.User{}, ErrNotFound
		}
		return model.User{}, err
	}
	u.Role = model.Role(role)
	u.CreatedAt = parseTS(createdAt)
	return u, nil
}

type scanner interface {
	Scan(dest ...any) error
}

func scanTask(s scanner) (model.Task, error) {
	var t model.Task
	var status, priority, createdAt, updatedAt string
	var dueDate sql.NullString
	if err := s.Scan(&t.ID, &t.Title, &t.Description, &status, &priority, &t.AssigneeID, &t.CreatedByID, &dueDate, &createdAt, &updatedAt); err != nil {
		return model.Task{}, err
	}
	t.Status = model.TaskStatus(status)
	t.Priority = model.TaskPriority(priority)
	t.CreatedAt = parseTS(createdAt)
	t.UpdatedAt = parseTS(updatedAt)
	if dueDate.Valid {
		dt := parseTS(dueDate.String)
		t.DueDate = &dt
	}
	return t, nil
}

func scanTaskRows(rows *sql.Rows) (model.Task, error) {
	return scanTask(rows)
}

func parseTS(v string) time.Time {
	if v == "" {
		return time.Time{}
	}
	if t, err := time.Parse(time.RFC3339Nano, v); err == nil {
		return t
	}
	if t, err := time.Parse(time.RFC3339, v); err == nil {
		return t
	}
	return time.Time{}
}
