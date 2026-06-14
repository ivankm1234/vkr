package service

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"corporate-task-service/internal/model"
)

var (
	ErrInvalidCredentials = errors.New("invalid credentials")
	ErrEmailAlreadyUsed   = errors.New("email already used")
	ErrUnauthorized       = errors.New("unauthorized")
	ErrValidation         = errors.New("validation failed")
)

type Service struct {
	store      Store
	secretKey  []byte
	tokenClock func() time.Time
}

type Store interface {
	CreateUser(u model.User) (model.User, error)
	GetUserByEmail(email string) (model.User, error)
	GetUserByID(id int64) (model.User, error)
	ListUsers() ([]model.User, error)
	SaveSession(token string, userID int64) error
	GetSessionUserID(token string) (int64, error)
	CreateTask(t model.Task) (model.Task, error)
	ListTasks() ([]model.Task, error)
	GetTaskByID(id int64) (model.Task, error)
	UpdateTask(t model.Task) error
}

func New(st Store, secretKey []byte) *Service {
	return &Service{
		store:      st,
		secretKey:  secretKey,
		tokenClock: time.Now,
	}
}

type RegisterInput struct {
	Name     string
	Email    string
	Password string
	Role     model.Role
}

type LoginInput struct {
	Email    string
	Password string
}

type CreateTaskInput struct {
	Title       string
	Description string
	Priority    model.TaskPriority
	AssigneeID  int64
	DueDate     *time.Time
}

type UpdateTaskInput struct {
	Title       *string
	Description *string
	Status      *model.TaskStatus
	Priority    *model.TaskPriority
	AssigneeID  *int64
	DueDate     **time.Time
}

func (s *Service) Register(input RegisterInput) (model.User, error) {
	input.Email = strings.ToLower(strings.TrimSpace(input.Email))
	input.Name = strings.TrimSpace(input.Name)
	if input.Name == "" || input.Email == "" || len(strings.TrimSpace(input.Password)) < 6 {
		return model.User{}, ErrValidation
	}
	if input.Role == "" {
		input.Role = model.RoleUser
	}
	if _, err := s.store.GetUserByEmail(input.Email); err == nil {
		return model.User{}, ErrEmailAlreadyUsed
	}
	user := model.User{
		Name:         input.Name,
		Email:        input.Email,
		Role:         input.Role,
		PasswordHash: hashPassword(input.Password),
	}
	created, err := s.store.CreateUser(user)
	if err != nil {
		return model.User{}, err
	}
	return created, nil
}

func (s *Service) Login(input LoginInput) (string, model.User, error) {
	input.Email = strings.ToLower(strings.TrimSpace(input.Email))
	u, err := s.store.GetUserByEmail(input.Email)
	if err != nil {
		return "", model.User{}, ErrInvalidCredentials
	}
	if hashPassword(input.Password) != u.PasswordHash {
		return "", model.User{}, ErrInvalidCredentials
	}
	token := s.issueToken(u.ID, u.Email)
	if err := s.store.SaveSession(token, u.ID); err != nil {
		return "", model.User{}, err
	}
	return token, u, nil
}

func (s *Service) GetUserByToken(token string) (model.User, error) {
	if token == "" {
		return model.User{}, ErrUnauthorized
	}
	userID, err := s.store.GetSessionUserID(token)
	if err != nil {
		return model.User{}, ErrUnauthorized
	}
	u, err := s.store.GetUserByID(userID)
	if err != nil {
		return model.User{}, ErrUnauthorized
	}
	return u, nil
}

func (s *Service) ListUsers() []model.User {
	users, err := s.store.ListUsers()
	if err != nil {
		return []model.User{}
	}
	return users
}

func (s *Service) CreateTask(actor model.User, input CreateTaskInput) (model.Task, error) {
	input.Title = strings.TrimSpace(input.Title)
	if input.Title == "" || input.AssigneeID <= 0 {
		return model.Task{}, ErrValidation
	}
	if input.Priority == "" {
		input.Priority = model.PriorityMedium
	}
	if _, err := s.store.GetUserByID(input.AssigneeID); err != nil {
		return model.Task{}, ErrValidation
	}
	task := model.Task{
		Title:       input.Title,
		Description: strings.TrimSpace(input.Description),
		Status:      model.TaskTodo,
		Priority:    input.Priority,
		AssigneeID:  input.AssigneeID,
		CreatedByID: actor.ID,
		DueDate:     input.DueDate,
	}
	created, err := s.store.CreateTask(task)
	if err != nil {
		return model.Task{}, err
	}
	return created, nil
}

func (s *Service) ListTasks(status string, assigneeID int64) []model.Task {
	all, err := s.store.ListTasks()
	if err != nil {
		return []model.Task{}
	}
	res := make([]model.Task, 0, len(all))
	for _, t := range all {
		if status != "" && string(t.Status) != status {
			continue
		}
		if assigneeID > 0 && t.AssigneeID != assigneeID {
			continue
		}
		res = append(res, t)
	}
	return res
}

func (s *Service) UpdateTask(taskID int64, input UpdateTaskInput) (model.Task, error) {
	t, err := s.store.GetTaskByID(taskID)
	if err != nil {
		return model.Task{}, err
	}
	if input.Title != nil {
		newTitle := strings.TrimSpace(*input.Title)
		if newTitle == "" {
			return model.Task{}, ErrValidation
		}
		t.Title = newTitle
	}
	if input.Description != nil {
		t.Description = strings.TrimSpace(*input.Description)
	}
	if input.Status != nil {
		t.Status = *input.Status
	}
	if input.Priority != nil {
		t.Priority = *input.Priority
	}
	if input.AssigneeID != nil {
		if _, err := s.store.GetUserByID(*input.AssigneeID); err != nil {
			return model.Task{}, ErrValidation
		}
		t.AssigneeID = *input.AssigneeID
	}
	if input.DueDate != nil {
		t.DueDate = *input.DueDate
	}
	if err := s.store.UpdateTask(t); err != nil {
		return model.Task{}, err
	}
	return s.store.GetTaskByID(taskID)
}

func (s *Service) AnalyticsOverview() model.AnalyticsOverview {
	tasks, err := s.store.ListTasks()
	if err != nil {
		return model.AnalyticsOverview{}
	}
	out := model.AnalyticsOverview{TotalTasks: len(tasks)}
	for _, t := range tasks {
		switch t.Status {
		case model.TaskTodo:
			out.TodoTasks++
		case model.TaskInProgress:
			out.InProgressTasks++
		case model.TaskDone:
			out.DoneTasks++
		}
	}
	return out
}

func hashPassword(password string) string {
	sum := sha256.Sum256([]byte(password))
	return hex.EncodeToString(sum[:])
}

func (s *Service) issueToken(userID int64, email string) string {
	ts := s.tokenClock().UnixNano()
	payload := fmt.Sprintf("%d:%s:%d", userID, email, ts)
	h := hmac.New(sha256.New, s.secretKey)
	_, _ = h.Write([]byte(payload))
	signature := hex.EncodeToString(h.Sum(nil))
	return payload + ":" + signature
}
