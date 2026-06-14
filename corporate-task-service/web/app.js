const state = { token: localStorage.getItem("cts_token") || "", users: [] };

const messageEl = document.getElementById("message");
const authState = document.getElementById("auth-state");
const authHint = document.getElementById("auth-hint");
const tabLogin = document.getElementById("tab-login");
const tabRegister = document.getElementById("tab-register");
const panelLogin = document.getElementById("panel-login");
const panelRegister = document.getElementById("panel-register");
const logoutBtn = document.getElementById("logout-btn");
const loginForm = document.getElementById("login-form");
const registerForm = document.getElementById("register-form");
const taskForm = document.getElementById("task-form");
const filtersForm = document.getElementById("filters-form");
const tasksBody = document.getElementById("tasks-body");
const analyticsEl = document.getElementById("analytics");

const isAuthPage = Boolean(loginForm && registerForm);
const isAppPage = Boolean(taskForm && filtersForm && tasksBody);

function setMessage(text, isError = false) {
  if (!messageEl) return;
  messageEl.textContent = text;
  messageEl.className = isError ? "message error" : "message";
}

function setAuthState() {
  const isAuthorized = Boolean(state.token);
  if (authState) authState.textContent = isAuthorized ? "Авторизован" : "Не авторизован";
  if (authHint) authHint.textContent = isAuthorized ? "Сессия активна" : "Не авторизован";
}

function setAuthTab(mode) {
  if (!tabLogin || !tabRegister || !panelLogin || !panelRegister) return;
  const isLogin = mode === "login";
  tabLogin.classList.toggle("active", isLogin);
  tabRegister.classList.toggle("active", !isLogin);
  panelLogin.classList.toggle("hidden", !isLogin);
  panelRegister.classList.toggle("hidden", isLogin);
}

async function api(path, options = {}) {
  const headers = { "Content-Type": "application/json", ...(options.headers || {}) };
  if (state.token) headers.Authorization = `Bearer ${state.token}`;
  const res = await fetch(path, { ...options, headers });
  const data = await res.json().catch(() => ({}));
  if (!res.ok) throw new Error(data.error || `HTTP ${res.status}`);
  return data;
}

function renderUsers(users) {
  const assigneeSelect = document.getElementById("assigneeId");
  const assigneeFilter = document.getElementById("assigneeFilter");
  if (!assigneeSelect || !assigneeFilter) return;
  assigneeSelect.innerHTML = "";
  assigneeFilter.innerHTML = '<option value="">Все</option>';
  for (const user of users) {
    const option = `<option value="${user.id}">${user.name} (${user.email})</option>`;
    assigneeSelect.insertAdjacentHTML("beforeend", option);
    assigneeFilter.insertAdjacentHTML("beforeend", option);
  }
}

function renderTasks(tasks) {
  if (!tasksBody) return;
  tasksBody.innerHTML = "";
  for (const task of tasks) {
    const user = state.users.find((u) => u.id === task.assigneeId);
    const assigneeText = user ? user.name : task.assigneeId;
    const dueDateText = task.dueDate ? new Date(task.dueDate).toLocaleString() : "-";
    tasksBody.insertAdjacentHTML("beforeend", `<tr><td>${task.id}</td><td>${task.title}</td><td>${task.status}</td><td>${task.priority}</td><td>${assigneeText}</td><td>${dueDateText}</td></tr>`);
  }
}

function renderAnalytics(overview) {
  if (!analyticsEl) return;
  analyticsEl.innerHTML = `
    <div class="metric"><strong>Total:</strong> ${overview.totalTasks}</div>
    <div class="metric"><strong>todo:</strong> ${overview.todoTasks}</div>
    <div class="metric"><strong>in_progress:</strong> ${overview.inProgressTasks}</div>
    <div class="metric"><strong>done:</strong> ${overview.doneTasks}</div>
  `;
}

async function loadUsers() {
  const users = await api("/api/v1/users");
  state.users = users;
  renderUsers(users);
}

async function loadTasks() {
  if (!isAppPage) return;
  const status = document.getElementById("statusFilter").value;
  const assigneeId = document.getElementById("assigneeFilter").value;
  const query = new URLSearchParams();
  if (status) query.set("status", status);
  if (assigneeId) query.set("assigneeId", assigneeId);
  const suffix = query.toString() ? `?${query.toString()}` : "";
  renderTasks(await api(`/api/v1/tasks${suffix}`));
}

async function loadAnalytics() {
  renderAnalytics(await api("/api/v1/analytics/overview"));
}

async function loadProtectedData() {
  if (!state.token) return;
  await loadUsers();
  await loadTasks();
  await loadAnalytics();
}

if (loginForm) {
  loginForm.addEventListener("submit", async (event) => {
    event.preventDefault();
    try {
      const email = document.getElementById("email").value.trim();
      const password = document.getElementById("password").value;
      const data = await api("/api/v1/auth/login", { method: "POST", body: JSON.stringify({ email, password }), headers: { Authorization: "" } });
      state.token = data.token;
      localStorage.setItem("cts_token", state.token);
      setAuthState();
      setMessage("Вход выполнен");
      window.location.href = "/app.html";
    } catch (error) {
      setMessage(`Ошибка входа: ${error.message}`, true);
    }
  });
}

if (registerForm) {
  registerForm.addEventListener("submit", async (event) => {
    event.preventDefault();
    try {
      const name = document.getElementById("registerName").value.trim();
      const email = document.getElementById("registerEmail").value.trim();
      const password = document.getElementById("registerPassword").value;
      const role = document.getElementById("registerRole").value;
      await api("/api/v1/auth/register", { method: "POST", body: JSON.stringify({ name, email, password, role }), headers: { Authorization: "" } });
      const loginEmail = document.getElementById("email");
      const loginPassword = document.getElementById("password");
      if (loginEmail) loginEmail.value = email;
      if (loginPassword) loginPassword.value = password;
      setAuthTab("login");
      setAuthState();
      setMessage("Регистрация выполнена. Теперь войдите через форму Вход.");
    } catch (error) {
      setMessage(`Ошибка регистрации: ${error.message}`, true);
    }
  });
}

if (taskForm) {
  taskForm.addEventListener("submit", async (event) => {
    event.preventDefault();
    try {
      const title = document.getElementById("title").value.trim();
      const description = document.getElementById("description").value.trim();
      const dueDateInput = document.getElementById("dueDate").value;
      const priority = document.getElementById("priority").value;
      const assigneeId = Number(document.getElementById("assigneeId").value);
      const payload = { title, description, priority, assigneeId };
      if (dueDateInput) {
        payload.dueDate = new Date(dueDateInput).toISOString();
      }
      await api("/api/v1/tasks", { method: "POST", body: JSON.stringify(payload) });
      taskForm.reset();
      await loadTasks();
      await loadAnalytics();
      setMessage("Задача создана");
    } catch (error) {
      setMessage(`Ошибка создания задачи: ${error.message}`, true);
    }
  });
}

if (filtersForm) {
  filtersForm.addEventListener("submit", async (event) => {
    event.preventDefault();
    try {
      await loadTasks();
      setMessage("Фильтры применены");
    } catch (error) {
      setMessage(`Ошибка загрузки задач: ${error.message}`, true);
    }
  });
}

if (tabLogin) tabLogin.addEventListener("click", () => setAuthTab("login"));
if (tabRegister) tabRegister.addEventListener("click", () => setAuthTab("register"));
if (logoutBtn) {
  logoutBtn.addEventListener("click", () => {
    state.token = "";
    localStorage.removeItem("cts_token");
    setAuthState();
    setMessage("Вы вышли из системы");
    if (isAppPage) window.location.href = "/";
  });
}

setAuthState();
setAuthTab("login");
if (isAuthPage && state.token) window.location.href = "/app.html";
if (isAppPage && !state.token) window.location.href = "/";
if (isAppPage && state.token) {
  loadProtectedData().catch((error) => {
    if ((error.message || "").toLowerCase().includes("unauthorized")) {
      state.token = "";
      localStorage.removeItem("cts_token");
      window.location.href = "/";
      return;
    }
    setMessage(`Ошибка загрузки: ${error.message}`, true);
  });
}
