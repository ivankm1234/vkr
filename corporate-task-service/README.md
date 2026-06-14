# Corporate Task Service

REST API for a corporate task management system:
- user registration and login
- role-aware user entity
- task management with statuses, assignees, priorities, due dates
- overview analytics by task statuses

## Tech Stack

- Go 1.22
- Standard library HTTP server (`net/http`)
- Layered architecture:
  - `internal/transport` - HTTP handlers
  - `internal/service` - business logic
  - `internal/store` - data access (in-memory)
  - `internal/model` - domain models

## Run

```bash
cd corporate-task-service
go run ./cmd/server
```

Server starts on `http://localhost:8080`.
Web UI auth page is available at `http://localhost:8080/`.
After login user is redirected to `http://localhost:8080/app.html`.

## API Endpoints

Public:
- `GET /healthz`
- `POST /api/v1/auth/register`
- `POST /api/v1/auth/login`

Protected (Bearer token):
- `GET /api/v1/users`
- `GET /api/v1/tasks`
- `POST /api/v1/tasks`
- `PATCH /api/v1/tasks/{id}`
- `GET /api/v1/analytics/overview`

## Quick Test Flow

1. Register:
```bash
curl -X POST http://localhost:8080/api/v1/auth/register \
  -H "Content-Type: application/json" \
  -d "{\"name\":\"Admin\",\"email\":\"admin@example.com\",\"password\":\"secret123\",\"role\":\"admin\"}"
```

2. Login and copy token:
```bash
curl -X POST http://localhost:8080/api/v1/auth/login \
  -H "Content-Type: application/json" \
  -d "{\"email\":\"admin@example.com\",\"password\":\"secret123\"}"
```

3. Create task:
```bash
curl -X POST http://localhost:8080/api/v1/tasks \
  -H "Authorization: Bearer <TOKEN>" \
  -H "Content-Type: application/json" \
  -d "{\"title\":\"Prepare sprint plan\",\"description\":\"Plan next sprint\",\"priority\":\"high\",\"assigneeId\":1}"
```

## Web UI Demo

1. Open `http://localhost:8080/` in browser.
2. Login with previously registered user credentials.
3. Use built-in forms to:
   - create tasks,
   - filter task list by status and assignee,
   - view analytics overview (`todo`, `in_progress`, `done`, `total`).

