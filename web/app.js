"use strict";

const state = { token: localStorage.getItem("token") || "", role: "", user: "" };

async function api(method, path, body) {
  const opts = { method, headers: {} };
  if (state.token) opts.headers["Authorization"] = "Bearer " + state.token;
  if (body !== undefined) {
    opts.headers["Content-Type"] = "application/json";
    opts.body = JSON.stringify(body);
  }
  const res = await fetch(path, opts);
  if (res.status === 401) { logout(); throw new Error("unauthorized"); }
  const text = await res.text();
  const data = text ? JSON.parse(text) : null;
  if (!res.ok) throw new Error((data && data.error) || res.statusText);
  return data;
}

const $ = (id) => document.getElementById(id);

// ---------- auth ----------
$("login-form").addEventListener("submit", async (e) => {
  e.preventDefault();
  $("login-error").textContent = "";
  try {
    const r = await api("POST", "/login", { username: $("username").value, password: $("password").value });
    state.token = r.token; state.role = r.role; state.user = r.username;
    localStorage.setItem("token", r.token);
    showApp();
  } catch (err) { $("login-error").textContent = err.message; }
});

$("logout").addEventListener("click", logout);
function logout() {
  state.token = ""; localStorage.removeItem("token");
  $("app").classList.add("hidden"); $("login").classList.remove("hidden");
}

async function showApp() {
  try {
    const me = await api("GET", "/v1/me");
    state.role = me.role; state.user = me.username;
  } catch { return logout(); }
  $("login").classList.add("hidden"); $("app").classList.remove("hidden");
  $("whoami").textContent = state.user + " (" + state.role + ")";
  await loadTypesAndImages();
  refreshAll();
}

// ---------- tabs ----------
document.querySelectorAll(".tab").forEach((t) => {
  t.addEventListener("click", () => {
    document.querySelectorAll(".tab").forEach((x) => x.classList.remove("active"));
    document.querySelectorAll(".tab-pane").forEach((x) => x.classList.remove("active"));
    t.classList.add("active");
    $("tab-" + t.dataset.tab).classList.add("active");
    refreshAll();
  });
});

function refreshAll() {
  loadInstances(); loadGroups(); loadSchedules(); loadJobs(); loadCost();
}

// ---------- instances ----------
async function loadTypesAndImages() {
  const types = await api("GET", "/v1/instance-types");
  const images = await api("GET", "/v1/images");
  $("new-type").innerHTML = types.map((t) => `<option value="${t.name}">${t.name} (${t.vcpu}vCPU/${t.memory_gb}GB, $${t.hourly_usd}/h)</option>`).join("");
  $("new-image").innerHTML = images.map((i) => `<option value="${i.id}">${i.name}</option>`).join("");
}

function stateBadge(s) { return `<span class="state state-${s}">${s}</span>`; }

async function loadInstances() {
  const list = await api("GET", "/v1/instances");
  $("instances").innerHTML = `<table><thead><tr>
    <th>Name</th><th>ID</th><th>Type</th><th>AZ</th><th>State</th><th>Actions</th></tr></thead><tbody>${
    list.map((i) => `<tr>
      <td>${i.name}</td><td class="muted small">${i.id}</td><td>${i.type}</td><td>${i.az}</td>
      <td>${stateBadge(i.state)}</td>
      <td><div class="actions">
        <button class="sm" onclick="instOp('${i.id}','start')">Start</button>
        <button class="sm warn" onclick="instOp('${i.id}','stop')">Stop</button>
        <button class="sm ghost" onclick="instOp('${i.id}','reboot')">Reboot</button>
        <button class="sm danger" onclick="instDelete('${i.id}')">Delete</button>
      </div></td></tr>`).join("")
    }</tbody></table>`;
}

window.instOp = async (id, op) => { try { await api("PUT", `/v1/instances/${id}/${op}`); refreshAll(); } catch (e) { alert(e.message); } };
window.instDelete = async (id) => { if (!confirm("Delete " + id + "?")) return; try { await api("DELETE", `/v1/instances/${id}`); refreshAll(); } catch (e) { alert(e.message); } };

$("create-instance").addEventListener("click", async () => {
  try {
    await api("POST", "/v1/instances", { name: $("new-name").value, type: $("new-type").value, image_id: $("new-image").value });
    $("new-name").value = ""; refreshAll();
  } catch (e) { alert(e.message); }
});

// ---------- groups ----------
async function loadGroups() {
  const groups = await api("GET", "/v1/groups");
  const instances = await api("GET", "/v1/instances");
  const rows = await Promise.all(groups.map(async (g) => {
    const m = await api("GET", `/v1/groups/${g.id}/members`);
    const ids = m.instance_ids || [];
    const checks = instances.map((i) => `<label class="chk"><input type="checkbox" value="${i.id}" ${ids.includes(i.id) ? "checked" : ""}> ${i.name} <span class="muted small">${stateBadge(i.state)}</span></label>`).join("");
    return `<tr>
      <td>${g.id}</td><td>${g.name}</td><td class="muted small">${g.description || ""}</td>
      <td><div class="checklist" id="gm-${g.id}">${checks || '<span class="muted small">no instances</span>'}</div></td>
      <td><div class="actions">
        <button class="sm" onclick="saveMembers(${g.id})">Save members</button>
        <button class="sm" onclick="groupOp(${g.id},'start')">Start all</button>
        <button class="sm warn" onclick="groupOp(${g.id},'stop')">Stop all</button>
        <button class="sm danger" onclick="groupDelete(${g.id})">Delete</button>
      </div></td></tr>`;
  }));
  $("groups").innerHTML = `<table><thead><tr><th>ID</th><th>Name</th><th>Description</th><th>Members</th><th>Actions</th></tr></thead><tbody>${rows.join("")}</tbody></table>`;
}

window.saveMembers = async (id) => {
  const box = $("gm-" + id);
  const ids = Array.from(box.querySelectorAll("input[type=checkbox]:checked")).map((c) => c.value);
  try { await api("POST", `/v1/groups/${id}/members`, { instance_ids: ids }); alert("saved " + ids.length + " member(s)"); refreshAll(); } catch (e) { alert(e.message); }
};
window.groupOp = async (id, op) => { try { const j = await api("POST", `/v1/groups/${id}/${op}`); alert(`${op}: ${j.message}`); refreshAll(); } catch (e) { alert(e.message); } };
window.groupDelete = async (id) => { if (!confirm("Delete group " + id + "?")) return; try { await api("DELETE", `/v1/groups/${id}`); refreshAll(); } catch (e) { alert(e.message); } };

$("create-group").addEventListener("click", async () => {
  try { await api("POST", "/v1/groups", { name: $("group-name").value, description: $("group-desc").value }); $("group-name").value = ""; $("group-desc").value = ""; refreshAll(); }
  catch (e) { alert(e.message); }
});

// ---------- schedules ----------
async function loadSchedules() {
  const list = await api("GET", "/v1/schedules");
  $("schedules").innerHTML = `<table><thead><tr>
    <th>ID</th><th>Name</th><th>Action</th><th>Target</th><th>Cron</th><th>Next run</th><th>Last run</th><th>Enabled</th><th>Actions</th></tr></thead><tbody>${
    list.map((s) => `<tr>
      <td>${s.id}</td><td>${s.name}</td><td>${s.action}</td>
      <td>${s.target_type}:${s.target_id}</td><td><code>${s.cron_expr}</code></td>
      <td class="muted small">${s.next_run_at ? new Date(s.next_run_at).toLocaleString() : "-"}</td>
      <td class="muted small">${s.last_run_at ? new Date(s.last_run_at).toLocaleString() : "-"}</td>
      <td>${s.enabled ? '<span class="state state-running">enabled</span>' : '<span class="state state-stopped">paused</span>'}</td>
      <td><div class="actions">
        <button class="sm" onclick="schRun(${s.id})">Run now</button>
        <button class="sm warn" onclick="schToggle(${s.id}, ${!s.enabled})">${s.enabled ? "Pause" : "Resume"}</button>
        <button class="sm danger" onclick="schDelete(${s.id})">Delete</button>
      </div></td></tr>`).join("")
    }</tbody></table>`;
}
window.schDelete = async (id) => { try { await api("DELETE", `/v1/schedules/${id}`); refreshAll(); } catch (e) { alert(e.message); } };
window.schToggle = async (id, enabled) => { try { await api("PATCH", `/v1/schedules/${id}`, { enabled }); refreshAll(); } catch (e) { alert(e.message); } };
window.schRun = async (id) => { try { const j = await api("POST", `/v1/schedules/${id}/run`); alert(`ran: ${j.message}`); refreshAll(); } catch (e) { alert(e.message); } };

$("create-schedule").addEventListener("click", async () => {
  try {
    await api("POST", "/v1/schedules", {
      name: $("sch-name").value, target_type: $("sch-target-type").value,
      target_id: $("sch-target-id").value, action: $("sch-action").value,
      cron_expr: $("sch-cron").value, enabled: true,
    });
    $("sch-name").value = ""; refreshAll();
  } catch (e) { alert(e.message); }
});

// ---------- jobs ----------
async function loadJobs() {
  const list = await api("GET", "/v1/jobs");
  $("jobs").innerHTML = `<table><thead><tr>
    <th>When</th><th>By</th><th>Action</th><th>Target</th><th>Status</th><th>Affected</th><th>Message</th></tr></thead><tbody>${
    list.map((j) => `<tr>
      <td class="muted small">${new Date(j.created_at).toLocaleString()}</td>
      <td>${j.actor === "system" ? '<span class="badge">system</span>' : (j.actor || "-")}</td>
      <td>${j.action}</td><td>${j.target_type}:${j.target_id}</td>
      <td class="status-${j.status}">${j.status}</td><td>${j.affected_count}</td>
      <td class="muted small">${j.message || ""}</td></tr>`).join("")
    }</tbody></table>`;
}

// ---------- cost ----------
async function loadCost() {
  const c = await api("GET", "/v1/cost/total");
  $("cost").innerHTML = `
    <div class="stat-grid">
      <div class="stat"><div class="v">$${c.total_monthly_usd}</div><div class="l">Current monthly</div></div>
      <div class="stat"><div class="v">$${c.potential_savings_usd}</div><div class="l">Saved (stopped)</div></div>
      <div class="stat"><div class="v">${c.running_count}</div><div class="l">Running</div></div>
      <div class="stat"><div class="v">${c.stopped_count}</div><div class="l">Stopped</div></div>
    </div>
    <h2>Top instances by cost</h2>
    <table><thead><tr><th>Instance</th><th>Type</th><th>State</th><th>Monthly $</th></tr></thead><tbody>${
      (c.top_instances || []).map((i) => `<tr><td>${i.name}</td><td>${i.type}</td><td>${stateBadge(i.state)}</td><td>$${i.monthly_usd}</td></tr>`).join("")
    }</tbody></table>
    <h2 style="margin-top:16px">By instance type</h2>
    <table><thead><tr><th>Type</th><th>Count</th><th>Monthly $</th></tr></thead><tbody>${
      (c.by_type || []).map((t) => `<tr><td>${t.type}</td><td>${t.count}</td><td>$${t.monthly_usd}</td></tr>`).join("")
    }</tbody></table>`;
}

// ---------- boot ----------
if (state.token) showApp();
