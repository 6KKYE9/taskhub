// TaskHub 前端逻辑：登录、看板、任务、标签。纯原生 JS，无框架依赖。
const $ = (sel) => document.querySelector(sel);
const api = async (path, opts = {}) => {
  const res = await fetch(path, {
    headers: { "Content-Type": "application/json" },
    credentials: "same-origin",
    ...opts,
  });
  const data = await res.json().catch(() => ({}));
  if (!res.ok) throw new Error(data.error || "请求失败");
  return data;
};

let state = { user: null, boards: [], currentBoard: null };

function toast(msg) {
  const el = $("#toast");
  el.textContent = msg;
  el.classList.remove("hidden");
  setTimeout(() => el.classList.add("hidden"), 2000);
}

function showAuthMsg(text, ok = false) {
  const el = $("#authMsg");
  el.textContent = text;
  el.className = "msg " + (ok ? "ok" : "err");
}

// ---------- 认证 ----------
$("#loginForm").addEventListener("submit", async (e) => {
  e.preventDefault();
  const f = e.target;
  try {
    const data = await api("/api/login", {
      method: "POST",
      body: JSON.stringify({ username: f.username.value, password: f.password.value }),
    });
    state.user = data.user;
    enterApp();
  } catch (err) {
    showAuthMsg(err.message);
  }
});

$("#showReg").addEventListener("click", (e) => {
  e.preventDefault();
  $("#loginForm").classList.add("hidden");
  $("#regForm").classList.remove("hidden");
});

$("#regForm").addEventListener("submit", async (e) => {
  e.preventDefault();
  const f = e.target;
  try {
    await api("/api/register", {
      method: "POST",
      body: JSON.stringify({
        username: f.username.value,
        email: f.email.value,
        display_name: f.display_name.value,
        password: f.password.value,
      }),
    });
    const login = await api("/api/login", {
      method: "POST",
      body: JSON.stringify({ username: f.username.value, password: f.password.value }),
    });
    state.user = login.user;
    enterApp();
  } catch (err) {
    showAuthMsg(err.message);
  }
});

// ---------- 进入主界面 ----------
function enterApp() {
  $("#authView").classList.add("hidden");
  $("#mainView").classList.remove("hidden");
  $("#userBox").innerHTML = `<span class="uname">${state.user.display_name}</span>
    <button class="logout" onclick="logout()">退出</button>`;
  loadBoards();
  loadDash();
}

async function logout() {
  await api("/api/logout", { method: "POST" }).catch(() => {});
  location.reload();
}

// ---------- 看板 ----------
async function loadBoards() {
  state.boards = await api("/api/boards");
  const ul = $("#boardList");
  ul.innerHTML = "";
  state.boards.forEach((b) => {
    const li = document.createElement("li");
    if (state.currentBoard && state.currentBoard.id === b.id) li.classList.add("active");
    li.innerHTML = `<span>${b.name}</span><span class="del" title="删除">×</span>`;
    li.querySelector("span").onclick = () => selectBoard(b);
    li.querySelector(".del").onclick = (e) => { e.stopPropagation(); removeBoard(b); };
    ul.appendChild(li);
  });
  if (!state.currentBoard && state.boards.length) selectBoard(state.boards[0]);
}

async function selectBoard(b) {
  state.currentBoard = b;
  $("#boardHeader").textContent = b.name;
  await loadTasks();
  loadBoards();
  connectStream(b.id); // 连上实时推送，别人改了能立刻看到
  loadActivities(b.id);
}

$("#addBoardForm").addEventListener("submit", async (e) => {
  e.preventDefault();
  const name = e.target.name.value.trim();
  if (!name) return;
  await api("/api/boards", { method: "POST", body: JSON.stringify({ name }) }).catch((err) => toast(err.message));
  e.target.reset();
  await loadBoards();
});

async function removeBoard(b) {
  if (!confirm(`删除看板「${b.name}」及其任务？`)) return;
  await api(`/api/boards/${b.id}`, { method: "DELETE" }).catch((err) => toast(err.message));
  if (state.currentBoard && state.currentBoard.id === b.id) state.currentBoard = null;
  await loadBoards();
}

// ---------- 任务 ----------
async function loadTasks() {
  if (!state.currentBoard) return;
  const tasks = await api(`/api/tasks?board=${state.currentBoard.id}`);
  ["todo", "in_progress", "done"].forEach((st) => ($("#list-" + st).innerHTML = ""));
  for (const t of tasks) {
    const tags = await api(`/api/tasks/tags/${t.id}`).catch(() => []);
    renderTask(t, tags);
  }
}

function renderTask(t, tags) {
  const el = document.createElement("div");
  const pri = t.priority === 3 ? "high" : t.priority === 1 ? "low" : "mid";
  el.className = "task " + pri;
  const due = t.due_date ? `📅 ${t.due_date.slice(0, 10)}` : "";
  const tagHtml = tags.map((x) => `<span class="tag">${x.name}</span>`).join("");
  el.innerHTML = `<div class="t-title">${escapeHtml(t.title)}</div>
    <div class="t-meta"><span>${statusText(t.status)}</span>${due}${tagHtml}</div>`;
  el.onclick = () => openTask(t);
  $("#list-" + t.status).appendChild(el);
}

function statusText(s) {
  return { todo: "待办", in_progress: "进行中", done: "已完成", archived: "归档" }[s] || s;
}
function escapeHtml(s) {
  return String(s).replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c]));
}

$("#addTaskForm").addEventListener("submit", async (e) => {
  e.preventDefault();
  const f = e.target;
  if (!state.currentBoard) return toast("请先选择看板");
  await api("/api/tasks", {
    method: "POST",
    body: JSON.stringify({
      board_id: state.currentBoard.id,
      title: f.title.value,
      priority: parseInt(f.priority.value, 10),
      due_date: f.due_date.value,
    }),
  }).catch((err) => toast(err.message));
  f.reset();
  await loadTasks();
  await loadDash();
});

// ---------- 任务详情弹窗 ----------
function openTask(t) {
  const mask = document.createElement("div");
  mask.className = "modal-mask";
  mask.innerHTML = `<div class="modal">
    <h3>编辑任务</h3>
    <label>标题</label><input id="m-title" value="${escapeHtml(t.title)}">
    <label>描述</label><textarea id="m-desc">${escapeHtml(t.description || "")}</textarea>
    <label>状态</label><select id="m-status">
      <option value="todo">待办</option>
      <option value="in_progress">进行中</option>
      <option value="done">已完成</option>
    </select>
    <label>优先级</label><select id="m-pri">
      <option value="1">低</option><option value="2">中</option><option value="3">高</option>
    </select>
    <label>加标签（回车添加）</label><input id="m-tag" placeholder="如 bug / 紧急">
    <div class="actions">
      <button class="save" id="m-save">保存</button>
      <button class="del" id="m-del">删除</button>
      <button class="cancel" id="m-cancel">取消</button>
    </div>
  </div>`;
  document.body.appendChild(mask);
  $("#m-status").value = t.status;
  $("#m-pri").value = String(t.priority);

  $("#m-cancel").onclick = () => mask.remove();
  $("#m-tag").addEventListener("keydown", async (e) => {
    if (e.key === "Enter") {
      e.preventDefault();
      const name = e.target.value.trim();
      if (name) {
        await api("/api/tasks/tags", { method: "POST", body: JSON.stringify({ task_id: t.id, name }) }).catch(() => {});
        e.target.value = "";
        await loadTasks();
      }
    }
  });
  $("#m-save").onclick = async () => {
    await api(`/api/tasks/${t.id}`, {
      method: "PUT",
      body: JSON.stringify({
        title: $("#m-title").value,
        description: $("#m-desc").value,
        status: $("#m-status").value,
        priority: parseInt($("#m-pri").value, 10),
      }),
    }).catch((err) => toast(err.message));
    mask.remove();
    await loadTasks();
    await loadDash();
  };
  $("#m-del").onclick = async () => {
    if (!confirm("删除该任务？")) return;
    await api(`/api/tasks/${t.id}`, { method: "DELETE" }).catch((err) => toast(err.message));
    mask.remove();
    await loadTasks();
    await loadDash();
  };
}

// ---------- 仪表盘 ----------
async function loadDash() {
  const s = await api("/api/dashboard");
  $("#dash").innerHTML = `
    <div class="stat"><span>看板</span><b>${s.boards}</b></div>
    <div class="stat"><span>任务总数</span><b>${s.tasks}</b></div>
    <div class="stat"><span>待办</span><b>${s.todo}</b></div>
    <div class="stat"><span>进行中</span><b>${s.in_progress}</b></div>
    <div class="stat"><span>已完成</span><b>${s.done}</b></div>`;
}

// ---------- 实时推送（SSE） ----------
let esConn = null;
function connectStream(boardID) {
  if (esConn) esConn.close(); // 切看板时先断旧连接
  esConn = new EventSource(`/api/stream?board=${boardID}`);
  esConn.onmessage = (ev) => {
    let msg;
    try { msg = JSON.parse(ev.data); } catch { return; }
    if (msg.type === "tasks_changed") {
      loadTasks();          // 任务有变动，刷新看板
      loadDash();
      if (state.currentBoard) loadActivities(state.currentBoard.id);
    } else if (msg.type === "activity") {
      if (state.currentBoard) loadActivities(state.currentBoard.id);
    }
  };
  esConn.onerror = () => { /* 断线 EventSource 会自动重连，这里不弹错 */ };
}

// ---------- 活动流 ----------
async function loadActivities(boardID) {
  const acts = await api(`/api/boards/activities?board=${boardID}&limit=20`).catch(() => []);
  const box = $("#activityList");
  if (!box) return;
  if (!acts.length) {
    box.innerHTML = `<div class="empty">还没有操作记录</div>`;
    return;
  }
  box.innerHTML = acts
    .map((a) => {
      const when = a.created_at ? a.created_at.replace("T", " ").slice(0, 16) : "";
      return `<div class="act"><span class="act-time">${when}</span><span class="act-detail">${escapeHtml(a.detail)}</span></div>`;
    })
    .join("");
}

// ---------- 分享链接 ----------
$("#shareBtn").addEventListener("click", async () => {
  if (!state.currentBoard) return toast("请先选择看板");
  const data = await api("/api/boards/share", {
    method: "POST",
    body: JSON.stringify({ board: state.currentBoard.id, enable: true }),
  }).catch((err) => {
    toast(err.message);
    return null;
  });
  if (!data) return;
  const url = `${location.origin}/share/${data.share_token}`;
  // 复制到剪贴板，并弹出链接
  navigator.clipboard?.writeText(url).catch(() => {});
  $("#shareUrl").value = url;
  $("#shareBox").classList.remove("hidden");
  toast("只读分享链接已生成并复制");
});

$("#copyShare").addEventListener("click", () => {
  const url = $("#shareUrl").value;
  navigator.clipboard?.writeText(url).catch(() => {});
  toast("已复制链接");
});

$("#closeShare").addEventListener("click", () => $("#shareBox").classList.add("hidden"));

$("#stopShare").addEventListener("click", async () => {
  if (!state.currentBoard) return;
  await api("/api/boards/share", {
    method: "DELETE",
    body: JSON.stringify({ board: state.currentBoard.id }),
  }).catch((err) => toast(err.message));
  $("#shareBox").classList.add("hidden");
  toast("已关闭分享");
});
