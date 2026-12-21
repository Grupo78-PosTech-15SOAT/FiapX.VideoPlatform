// Front-end mínimo para demonstração: login/cadastro, upload múltiplo, status em tempo real e download.
const API = '/api';
const $ = (id) => document.getElementById(id);
let pollTimer = null;

const session = {
  get token() { return localStorage.getItem('token'); },
  get user() { return JSON.parse(localStorage.getItem('user') || 'null'); },
  save(token, user) { localStorage.setItem('token', token); localStorage.setItem('user', JSON.stringify(user)); },
  clear() { localStorage.removeItem('token'); localStorage.removeItem('user'); },
};

async function api(path, options = {}) {
  const headers = { ...(options.headers || {}) };
  if (session.token) headers.Authorization = `Bearer ${session.token}`;
  const res = await fetch(API + path, { ...options, headers });
  if (res.status === 401 && session.token) { logout(); throw new Error('Sessão expirada. Entre novamente.'); }
  return res;
}

async function errorText(res) {
  try { return (await res.json()).error || res.statusText; } catch { return res.statusText; }
}

// ---------- autenticação
document.querySelectorAll('.tab').forEach((tab) => tab.addEventListener('click', () => {
  document.querySelectorAll('.tab').forEach((t) => t.classList.toggle('active', t === tab));
  $('loginForm').hidden = tab.dataset.tab !== 'login';
  $('registerForm').hidden = tab.dataset.tab !== 'register';
  setAuthMsg('');
}));

function setAuthMsg(text, ok = false) { $('authMsg').textContent = text; $('authMsg').classList.toggle('ok', ok); }

$('loginForm').addEventListener('submit', async (e) => {
  e.preventDefault();
  const body = Object.fromEntries(new FormData(e.target));
  const res = await api('/auth/login', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) });
  if (!res.ok) return setAuthMsg(await errorText(res));
  const data = await res.json();
  session.save(data.access_token, data.user);
  showApp();
});

$('registerForm').addEventListener('submit', async (e) => {
  e.preventDefault();
  const body = Object.fromEntries(new FormData(e.target));
  const res = await api('/auth/register', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) });
  if (!res.ok) return setAuthMsg(await errorText(res));
  document.querySelector('[data-tab="login"]').click();
  $('loginForm').email.value = body.email;
  setAuthMsg('Conta criada! Faça login.', true);
});

function logout() { session.clear(); clearInterval(pollTimer); showAuth(); }
$('logoutBtn').addEventListener('click', logout);

function showAuth() { $('authView').hidden = false; $('appView').hidden = true; $('session').hidden = true; }
function showApp() {
  $('authView').hidden = true; $('appView').hidden = false; $('session').hidden = false;
  $('userName').textContent = session.user?.name || '';
  loadVideos();
  clearInterval(pollTimer);
  pollTimer = setInterval(loadVideos, 3000);
}

// ---------- upload (cada arquivo em uma requisição paralela, com barra de progresso)
const dropzone = $('dropzone');
dropzone.addEventListener('dragover', (e) => { e.preventDefault(); dropzone.classList.add('over'); });
dropzone.addEventListener('dragleave', () => dropzone.classList.remove('over'));
dropzone.addEventListener('drop', (e) => { e.preventDefault(); dropzone.classList.remove('over'); uploadFiles(e.dataTransfer.files); });
$('fileInput').addEventListener('change', (e) => { uploadFiles(e.target.files); e.target.value = ''; });

function uploadFiles(files) { [...files].forEach(uploadFile); }

function uploadFile(file) {
  const li = document.createElement('li');
  li.innerHTML = '<span></span><progress max="100" value="0"></progress><span class="hint">enviando</span>';
  li.children[0].textContent = file.name;
  $('uploads').prepend(li);

  const form = new FormData();
  form.append('video', file);
  const xhr = new XMLHttpRequest();
  xhr.open('POST', `${API}/videos`);
  xhr.setRequestHeader('Authorization', `Bearer ${session.token}`);
  xhr.upload.onprogress = (e) => { if (e.lengthComputable) li.children[1].value = (e.loaded / e.total) * 100; };
  xhr.onload = () => {
    let msg = 'na fila ✓';
    if (xhr.status !== 202) { try { msg = JSON.parse(xhr.responseText).error; } catch { msg = `erro ${xhr.status}`; } }
    li.children[2].textContent = msg;
    li.children[2].className = xhr.status === 202 ? 'hint' : 'err';
    loadVideos();
    if (xhr.status === 202) setTimeout(() => li.remove(), 4000);
  };
  xhr.onerror = () => { li.children[2].textContent = 'falha de rede'; li.children[2].className = 'err'; };
  xhr.send(form);
}

// ---------- listagem de status
const STATUS_LABEL = { PENDING: 'Na fila', PROCESSING: 'Processando', DONE: 'Concluído', FAILED: 'Falhou' };

async function loadVideos() {
  try {
    const res = await api('/videos');
    if (!res.ok) return;
    renderVideos((await res.json()).videos);
  } catch { /* sessão expirada já tratada em api() */ }
}

function renderVideos(videos) {
  const tbody = $('videos');
  if (!videos.length) { tbody.innerHTML = '<tr><td colspan="6" class="empty">Nenhum vídeo enviado ainda.</td></tr>'; return; }
  tbody.replaceChildren(...videos.map((v) => {
    const tr = document.createElement('tr');
    const cells = [v.filename, formatSize(v.size_bytes), '', v.frame_count || '-', new Date(v.created_at).toLocaleString('pt-BR'), ''];
    cells.forEach((c) => { const td = document.createElement('td'); td.textContent = c; tr.appendChild(td); });

    const badge = document.createElement('span');
    badge.className = `badge ${v.status}`;
    badge.textContent = STATUS_LABEL[v.status] || v.status;
    tr.children[2].appendChild(badge);
    if (v.error) { const err = document.createElement('span'); err.className = 'err'; err.textContent = v.error; tr.children[2].appendChild(err); }

    if (v.status === 'DONE') {
      const btn = document.createElement('button');
      btn.textContent = 'Baixar zip';
      btn.onclick = () => download(v, btn);
      tr.children[5].appendChild(btn);
    }
    return tr;
  }));
}

async function download(video, btn) {
  btn.disabled = true;
  try {
    const res = await api(`/videos/${video.id}/download`);
    if (!res.ok) throw new Error(await errorText(res));
    const url = URL.createObjectURL(await res.blob());
    const a = Object.assign(document.createElement('a'), { href: url, download: video.filename.replace(/\.[^.]+$/, '') + '_frames.zip' });
    a.click();
    URL.revokeObjectURL(url);
  } catch (e) { alert(e.message); } finally { btn.disabled = false; }
}

function formatSize(bytes) {
  if (!bytes) return '0 B';
  const units = ['B', 'KB', 'MB', 'GB'];
  const i = Math.min(Math.floor(Math.log(bytes) / Math.log(1024)), units.length - 1);
  return `${(bytes / 1024 ** i).toFixed(1)} ${units[i]}`;
}

session.token ? showApp() : showAuth();
