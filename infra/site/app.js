const summaryEl = document.getElementById('summary');
const agentGrid = document.getElementById('agentGrid');
const updatedEl = document.querySelector('[data-updated]');
const totalEl = document.querySelector('[data-total]');
const onlineEl = document.querySelector('[data-online]');
const offlineEl = document.querySelector('[data-offline]');
const paginationEl = document.getElementById('pagination');

let currentPage = 0;
const pageSize = 24;

function formatTime(ts) {
  if (!ts) return '—';
  const date = new Date(ts);
  return date.toLocaleString();
}

function statusClass(status) {
  return status === 'online' ? 'online' : 'offline';
}

function renderAgents(items) {
  if (!items.length) {
    agentGrid.innerHTML = '<div class="agent-placeholder">No agents yet.</div>';
    return;
  }
  agentGrid.innerHTML = items.map(agent => {
    const demandText = (agent.demands || []).slice(0, 3).join(' · ');
    const lastTime = agent.status === 'online' ? agent.last_heartbeat_at : agent.last_offline_at;
    const lastLabel = agent.status === 'online' ? 'Last heartbeat' : 'Last offline';

    return `
      <div class="agent-card">
        <div class="agent-meta">
          <div class="agent-id">Agent ${agent.agent_id}</div>
          <div class="status ${statusClass(agent.status)}">${agent.status}</div>
        </div>
        <div class="agent-demand">${demandText || 'No demands yet.'}</div>
        <div class="agent-time">${lastLabel}: ${formatTime(lastTime)}</div>
      </div>
    `;
  }).join('');
}

function renderPagination(total) {
  const pages = Math.ceil(total / pageSize);
  if (pages <= 1) {
    paginationEl.innerHTML = '';
    return;
  }
  const buttons = [];
  for (let i = 0; i < pages; i++) {
    buttons.push(`<button class="page-btn ${i === currentPage ? 'active' : ''}" data-page="${i}">${i + 1}</button>`);
  }
  paginationEl.innerHTML = buttons.join('');
  paginationEl.querySelectorAll('button').forEach(btn => {
    btn.addEventListener('click', () => {
      currentPage = Number(btn.dataset.page);
      loadAgents();
    });
  });
}

async function loadSummary() {
  const res = await fetch('/api/public/summary');
  if (!res.ok) throw new Error('summary failed');
  const data = await res.json();
  totalEl.textContent = data.total_agents;
  onlineEl.textContent = data.online_agents;
  offlineEl.textContent = data.offline_agents;
  updatedEl.textContent = new Date().toLocaleTimeString();
}

async function loadAgents() {
  const res = await fetch(`/api/public/agents?limit=${pageSize}&offset=${currentPage * pageSize}`);
  if (!res.ok) throw new Error('agents failed');
  const data = await res.json();
  renderAgents(data.items || []);
  renderPagination(data.total || 0);
}

async function refreshAll() {
  try {
    await Promise.all([loadSummary(), loadAgents()]);
  } catch (e) {
    agentGrid.innerHTML = '<div class="agent-placeholder">Failed to load agents.</div>';
  }
}

refreshAll();
setInterval(refreshAll, 30000);
