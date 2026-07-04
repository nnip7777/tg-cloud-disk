const tg = window.Telegram.WebApp;
let currentPath = '/';
let fileList = [];
let selectedItem = null;
let pathHistory = ['/'];

const API_BASE = window.location.origin + '/api';

tg.ready();
tg.expand();

function navigateTo(path) {
    currentPath = path;
    pathHistory.push(path);
    updateBreadcrumb();
    loadFiles();
}

function goBack() {
    if (pathHistory.length > 1) {
        pathHistory.pop();
        currentPath = pathHistory[pathHistory.length - 1];
        updateBreadcrumb();
        loadFiles();
    }
}

function updateBreadcrumb() {
    const bc = document.getElementById('breadcrumb');
    const parts = currentPath.split('/').filter(Boolean);
    let html = '<span class="crumb" onclick="navigateTo(\'/\')">Хранилище</span>';
    let p = '';
    parts.forEach((part, i) => {
        p += '/' + part;
        const isLast = i === parts.length - 1;
        if (isLast) {
            html += ' / <span>' + esc(part) + '</span>';
        } else {
            html += ' / <span class="crumb" onclick="navigateTo(\'' + p + '\')">' + esc(part) + '</span>';
        }
    });
    bc.innerHTML = html;
    document.getElementById('back-btn').classList.toggle('hidden', pathHistory.length <= 1);
    document.getElementById('title').textContent = parts.length > 0 ? parts[parts.length - 1] : 'Мои файлы';
}

async function loadFiles() {
    const list = document.getElementById('file-list');
    const loading = document.getElementById('loading');
    const empty = document.getElementById('empty-state');
    
    list.innerHTML = '';
    list.appendChild(loading);
    loading.classList.remove('hidden');
    empty.classList.add('hidden');
    
    try {
        const r = await fetch(API_BASE + '/files?path=' + encodeURIComponent(currentPath));
        if (!r.ok) throw new Error('Failed');
        const data = await r.json();
        fileList = data.files || [];
        loading.classList.add('hidden');
        
        if (fileList.length === 0) {
            empty.classList.remove('hidden');
        } else {
            renderFiles();
        }
        updateStats(data.stats);
    } catch (e) {
        loading.classList.add('hidden');
        list.innerHTML = '<div class="loading"><p>Ошибка загрузки</p></div>';
    }
}

function renderFiles() {
    const list = document.getElementById('file-list');
    list.innerHTML = '';
    
    const sorted = [...fileList].sort((a, b) => {
        if (a.type === 'directory' && b.type !== 'directory') return -1;
        if (a.type !== 'directory' && b.type === 'directory') return 1;
        return a.name.localeCompare(b.name);
    });
    
    sorted.forEach(file => {
        const item = document.createElement('div');
        item.className = 'file-item';
        item.onclick = () => {
            if (file.type === 'directory') {
                navigateTo(file.path);
            } else {
                showContextMenu(file);
            }
        };
        
        const icon = getFileIcon(file);
        const meta = file.type === 'directory' 
            ? (file.block_count || 0) + ' элементов'
            : formatSize(file.size);
        
        item.innerHTML = '<div class="file-icon">' + icon + '</div>' +
            '<div class="file-info">' +
            '<div class="file-name">' + esc(file.name) + '</div>' +
            '<div class="file-meta">' + meta + '</div>' +
            '</div>' +
            '<button class="file-action" onclick="event.stopPropagation(); showContextMenu(' + JSON.stringify(file).replace(/"/g, '&quot;') + ')">⋯</button>';
        
        list.appendChild(item);
    });
}

function getFileIcon(file) {
    if (file.type === 'directory') return '📁';
    const ext = file.name.split('.').pop().toLowerCase();
    const icons = {
        'jpg': '🖼', 'jpeg': '🖼', 'png': '🖼', 'gif': '🖼', 'webp': '🖼',
        'mp4': '🎬', 'avi': '🎬', 'mov': '🎬',
        'mp3': '🎵', 'wav': '🎵',
        'pdf': '📕', 'doc': '📘', 'docx': '📘',
        'xls': '📗', 'xlsx': '📗',
        'zip': '📦', 'rar': '📦', '7z': '📦',
        'txt': '📝', 'md': '📝',
    };
    return icons[ext] || '📄';
}

function showContextMenu(file) {
    selectedItem = file;
    document.getElementById('context-title').textContent = file.name;
    document.getElementById('context-menu').classList.remove('hidden');
}

function hideContextMenu() {
    document.getElementById('context-menu').classList.add('hidden');
    selectedItem = null;
}

function uploadFile(type) {
    document.getElementById(type === 'image' ? 'image-input' : 'file-input').click();
}

async function handleFileSelect(event) {
    const file = event.target.files[0];
    if (!file) return;
    
    const path = currentPath === '/' ? '/' + file.name : currentPath + '/' + file.name;
    
    showProgress('Загрузка ' + file.name);
    
    const formData = new FormData();
    formData.append('file', file);
    formData.append('path', path);
    
    try {
        const xhr = new XMLHttpRequest();
        xhr.upload.onprogress = (e) => {
            if (e.lengthComputable) {
                const pct = Math.round((e.loaded / e.total) * 100);
                document.getElementById('progress-fill').style.width = pct + '%';
                document.getElementById('progress-text').textContent = pct + '%';
            }
        };
        xhr.onload = () => {
            hideProgress();
            if (xhr.status === 200) {
                tg.HapticFeedback.notificationOccurred('success');
                loadFiles();
            } else {
                alert('Ошибка: ' + xhr.statusText);
            }
        };
        xhr.onerror = () => {
            hideProgress();
            alert('Ошибка сети');
        };
        xhr.open('POST', API_BASE + '/upload');
        xhr.send(formData);
    } catch (e) {
        hideProgress();
        alert('Ошибка: ' + e.message);
    }
    
    event.target.value = '';
}

function createFolder() {
    const name = prompt('Имя папки:');
    if (!name) return;
    
    const path = currentPath === '/' ? '/' + name : currentPath + '/' + name;
    
    fetch(API_BASE + '/mkdir', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ path: path })
    })
    .then(r => r.json())
    .then(() => {
        tg.HapticFeedback.notificationOccurred('success');
        loadFiles();
    })
    .catch(e => alert('Ошибка: ' + e.message));
}

function downloadItem() {
    if (!selectedItem) return;
    hideContextMenu();
    
    showProgress('Скачивание ' + selectedItem.name);
    
    fetch(API_BASE + '/download?path=' + encodeURIComponent(selectedItem.path))
    .then(r => r.blob())
    .then(blob => {
        hideProgress();
        const url = URL.createObjectURL(blob);
        const a = document.createElement('a');
        a.href = url;
        a.download = selectedItem.name;
        document.body.appendChild(a);
        a.click();
        document.body.removeChild(a);
        URL.revokeObjectURL(url);
    })
    .catch(e => {
        hideProgress();
        alert('Ошибка: ' + e.message);
    });
}

function renameItem() {
    if (!selectedItem) return;
    hideContextMenu();
    
    const newName = prompt('Новое имя:', selectedItem.name);
    if (!newName || newName === selectedItem.name) return;
    
    const newPath = selectedItem.path.replace(selectedItem.name, newName);
    
    fetch(API_BASE + '/rename', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ old_path: selectedItem.path, new_path: newPath })
    })
    .then(r => r.json())
    .then(() => loadFiles())
    .catch(e => alert('Ошибка: ' + e.message));
}

function showInfo() {
    if (!selectedItem) return;
    hideContextMenu();
    
    alert('Имя: ' + selectedItem.name + '\n' +
          'Размер: ' + formatSize(selectedItem.size) + '\n' +
          'Блоков: ' + (selectedItem.block_count || 0) + '\n' +
          'Создан: ' + new Date(selectedItem.created_at).toLocaleString('ru'));
}

function deleteItem() {
    if (!selectedItem) return;
    hideContextMenu();
    
    if (!confirm('Удалить "' + selectedItem.name + '"?')) return;
    
    fetch(API_BASE + '/delete', {
        method: 'DELETE',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ path: selectedItem.path })
    })
    .then(r => r.json())
    .then(() => loadFiles())
    .catch(e => alert('Ошибка: ' + e.message));
}

function showProgress(title) {
    document.getElementById('progress-title').textContent = title;
    document.getElementById('progress-fill').style.width = '0%';
    document.getElementById('progress-text').textContent = '0%';
    document.getElementById('progress-modal').classList.remove('hidden');
}

function hideProgress() {
    document.getElementById('progress-modal').classList.add('hidden');
}

function updateStats(stats) {
    if (!stats) return;
    document.getElementById('stats-text').textContent = 
        stats.file_count + ' файлов • ' + formatSize(stats.total_size);
}

function formatSize(bytes) {
    if (!bytes) return '0 B';
    const u = ['B', 'KB', 'MB', 'GB'];
    const i = Math.floor(Math.log(bytes) / Math.log(1024));
    return (bytes / Math.pow(1024, i)).toFixed(1) + ' ' + u[i];
}

function esc(t) {
    const d = document.createElement('div');
    d.textContent = t;
    return d.innerHTML;
}

updateBreadcrumb();
loadFiles();
