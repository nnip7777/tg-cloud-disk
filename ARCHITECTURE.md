# tg-cloud-disk — Архитектура

## Концепция

Облачный диск, использующий Telegram каналы/чаты как носители с RAID-подобной организацией и файловой системой поверх. LVM-подобная модель: Telegram chats → Carriers → RAID arrays → FS.

## Стек

| Компонент | Технология | Причина |
|-----------|-----------|---------|
| Ядро | **Go** | gotd/td (MTProto), bazil.org/fuse |
| MTProto | **gotd/td** | Лучшая Go-библиотека для Telegram API |
| RAID | **RAID 1/10** | Простота, надёжность Telegram инфраструктуры |
| FUSE | **bazil.org/fuse** | Нативная FS для Linux/macOS |
| Windows | **winfsp** через CGo или отдельный клиент | WinFsp |
| Метаданные | **SQLite** | Локальная БД для карты файл→блоки→носители |
| Кэш | **LRU** (hashicorp/golang-lru) | Горячие данные |

## Уровни архитектуры

```
┌─────────────────────────────────────────────────┐
│  Клиенты                                        │
│  ┌──────────┐ ┌──────────┐ ┌──────────────────┐ │
│  │ Telegram  │ │ FUSE挂载  │ │ CLI / GUI        │ │
│  │ Mini App  │ │ (Linux/Mac)│ │ (все платформы)  │ │
│  │ (все платформы)│ │          │ │                  │ │
│  └────┬─────┘ └────┬─────┘ └───────┬──────────┘ │
│       └─────────────┼───────────────┘            │
├─────────────────────┼───────────────────────────┤
│  Web API            │  (для Mini App)            │
│  ┌──────────────────┴──────────────────────┐     │
│  │  REST / WebSocket                       │     │
│  │  Авторизация: Telegram Login Widget     │     │
│  │  Endpoints: /api/files, /api/upload,    │     │
│  │             /api/download, /api/delete   │     │
│  └──────────────────┬──────────────────────┘     │
├─────────────────────┼───────────────────────────┤
│  Файловая система   │  (виртуальная)            │
│  ┌──────────────────┴──────────────────────┐     │
│  │  FS Layer: path → file_id → blocks      │     │
│  │  Operations: read, write, list, delete   │     │
│  └──────────────────┬──────────────────────┘     │
├─────────────────────┼───────────────────────────┤
│  Dedup Layer        │                           │
│  ┌──────────────────┴──────────────────────┐     │
│  │  Block-level dedup (256KB)              │     │
│  │  Content-addressable: hash → block_id   │     │
│  │  Ref counting: block shared files       │     │
│  └──────────────────┬──────────────────────┘     │
├─────────────────────┼───────────────────────────┤
│  RAID Layer         │                           │
│  ┌──────────────────┴──────────────────────┐     │
│  │  RAID 1: mirror (1 блок → N носителей)  │     │
│  │  RAID 10: stripe + mirror               │     │
│  │  Конфигурация: level, replicas          │     │
│  └──────────────────┬──────────────────────┘     │
├─────────────────────┼───────────────────────────┤
│  Carrier Manager    │                           │
│  ┌──────────────────┴──────────────────────┐     │
│  │  Носители = чаты/папки в Telegram        │     │
│  │  Thin provisioning (выделение по мере)   │     │
│  │  Health check + auto-switch              │     │
│  │  Snapshot (моментальный снимок)          │     │
│  │  Rate Limiter: контроль частоты запросов │     │
│  └──────────────────┬──────────────────────┘     │
├─────────────────────┼───────────────────────────┤
│  Telegram MTProto   │                           │
│  ┌──────────────────┴──────────────────────┐     │
│  │  gotd/td: авторизация, загрузка/чтение   │     │
│  │  Блоки ≤1MB (лимит 2GB, запас)          │     │
│  │  Multi-session: параллельные соединения  │     │
│  └──────────────────┬──────────────────────┘     │
├─────────────────────┼───────────────────────────┤
│  Telegram Channels/Chats                         │
│  ┌──────────────────┴──────────────────────┐     │
│  │  CH-1: "Основное хранилище" (папка /)   │     │
│  │  CH-2: "Бэкап" (папка /backup)          │     │
│  │  CH-3: "Архив" (папка /archive)         │     │
│  │  ...                                     │     │
│  └─────────────────────────────────────────┘     │
└─────────────────────────────────────────────────┘
```

## Telegram Mini App

### Как работает:
1. Пользователь открывает Telegram (macOS/iOS/Android/Windows)
2. Заходит в бот или канал
3. Нажимает кнопку "Открыть хранилище"
4. Открывается Mini App (встроенный браузер)
5. Видит файловый браузер с папками и файлами
6. Может: загружать, скачивать, удалять, создавать папки

### Преимущества:
- **Без установки** — работает в любом Telegram
- **Авторизация** — через Telegram (без паролей)
- **Нативный UI** — кнопки, меню, прогресс-бары
- **Быстрый доступ** — один клик от чата к файлам
- **Кроссплатформенность** — macOS, Windows, Linux, iOS, Android

### Реализация Frontend:
```html
<!-- mini-app/index.html -->
<!DOCTYPE html>
<html>
<head>
  <title>TG Cloud Disk</title>
  <script src="https://telegram.org/js/telegram-web-app.js"></script>
</head>
<body>
  <div id="app">
    <h1>Мои файлы</h1>
    <div id="file-list"></div>
    <button id="upload-btn">Загрузить файл</button>
  </div>
  <script>
    const tg = window.Telegram.WebApp;
    tg.ready();
    
    // Получить файлы
    fetch('/api/files')
      .then(r => r.json())
      .then(files => renderFiles(files));
    
    // Загрузить файл
    document.getElementById('upload-btn').onclick = () => {
      const input = document.createElement('input');
      input.type = 'file';
      input.onchange = (e) => uploadFile(e.target.files[0]);
      input.click();
    };
  </script>
</body>
</html>
```

### Реализация Backend (Go):
```go
// cmd/web/main.go
package main

import (
    "net/http"
    "github.com/tg-cloud-disk/internal/api"
    "github.com/tg-cloud-disk/internal/storage"
)

func main() {
    storage := storage.New(...)
    handler := api.NewHandler(storage)
    
    http.HandleFunc("/api/files", handler.ListFiles)
    http.HandleFunc("/api/upload", handler.UploadFile)
    http.HandleFunc("/api/download", handler.DownloadFile)
    http.HandleFunc("/api/delete", handler.DeleteFile)
    
    // Mini App static files
    http.Handle("/", http.FileServer(http.Dir("mini-app")))
    
    http.ListenAndServe(":8080", nil)
}
```

### Авторизация:
```go
// internal/api/auth.go
func VerifyTelegramAuth(initData string, botToken string) bool {
    // Парсим initData от Telegram
    // Проверяем подпись HMAC-SHA-256
    // Возвращаем user_id
}
```

## Модель данных

### Блочный дедуп

```
Файл: document.pdf (5MB)
  → Split into blocks of 256KB:
    block[0]: hash=abc123  (256KB)
    block[1]: hash=def456  (256KB)
    block[2]: hash=789ghi  (256KB)
    block[3]: hash=jkl012  (256KB)
    block[4]: hash=mno345  (256KB)  ← меньше 256KB

Другой файл: report.pdf (3MB)
  → Split into blocks:
    block[0]: hash=abc123  (256KB)  ← ТОТ ЖЕ! Ссылка, не копия
    block[1]: hash=pqr678  (256KB)
    block[2]: hash=stu901  (256KB)
    block[3]: hash=vwx234  (256KB)

Итого: 2 файла = 8 уникальных блоков вместо 10.
```

### RAID уровни

#### RAID 1 (Mirror)
```
Каждый блок дублируется на N носителей:
  CH-1: block[abc123], block[def456], block[789ghi]
  CH-2: block[abc123], block[def456], block[789ghi]
```

#### RAID 10 (Stripe + Mirror)
```
Блоки разбиваются на полосы, каждая полоса дублируется:
  Стрipe 0: block[abc123], block[def456]
  Стрipe 1: block[789ghi], block[jkl012]
  
  CH-1: stripe[0], stripe[1]
  CH-2: stripe[0], stripe[1]
```

### Thin Provisioning

```
Носители не заполняются сразу:
  CH-1: capacity=0, max_capacity=2GB
  CH-2: capacity=0, max_capacity=2GB
  
При записи:
  1. Вычисляем хеш блока
  2. Если блок уже есть в системе → ref_count++
  3. Если нового → загружаем на носитель, capacity += block_size
```

### Snapshot

```
Моментальный снимок носителя:
  1. Записываем текущий ref_count для всех блоков
  2. При удалении через snapshot → проверяем ref_count
  3. Если ref_count > 0 → не удаляем (блок нужен другому снимку)
```

### Метаданные (SQLite)

```sql
-- Файлы
CREATE TABLE files (
    id          TEXT PRIMARY KEY,
    name        TEXT NOT NULL,
    path        TEXT NOT NULL UNIQUE,
    size        INTEGER NOT NULL,
    mime_type   TEXT,
    created_at  DATETIME,
    updated_at  DATETIME,
    block_count INTEGER NOT NULL,
    raid_level  TEXT NOT NULL,      -- 'raid1' или 'raid10'
    replicas    INTEGER NOT NULL,   -- количество копий
    block_size  INTEGER NOT NULL    -- размер блока (256KB)
);

-- Блоки (content-addressable)
CREATE TABLE blocks (
    id          TEXT PRIMARY KEY,  -- SHA-256 хеш
    size        INTEGER NOT NULL,
    ref_count   INTEGER NOT NULL DEFAULT 1,  -- количество ссылок
    created_at  DATETIME
);

-- Файл → Блоки (связь)
CREATE TABLE file_blocks (
    file_id     TEXT NOT NULL REFERENCES files(id),
    block_index INTEGER NOT NULL,  -- порядок в файле
    block_id    TEXT NOT NULL REFERENCES blocks(id),
    UNIQUE(file_id, block_index)
);

-- Блоки → Носители (где хранится)
CREATE TABLE block_copies (
    block_id    TEXT NOT NULL REFERENCES blocks(id),
    carrier_id  TEXT NOT NULL,
    message_id  INTEGER NOT NULL,  -- Telegram message_id
    stripe      INTEGER NOT NULL DEFAULT 0,  -- для RAID 10
    UNIQUE(block_id, carrier_id)
);

-- Носители (чаты/папки)
CREATE TABLE carriers (
    id          TEXT PRIMARY KEY,
    name        TEXT NOT NULL,
    chat_id     INTEGER NOT NULL,
    folder_id   INTEGER,
    capacity    INTEGER NOT NULL,  -- использовано байт
    max_capacity INTEGER NOT NULL, -- максимальная вместимость
    status      TEXT NOT NULL      -- 'active', 'full', 'error', 'snapshot'
);

-- Снимки
CREATE TABLE snapshots (
    id          TEXT PRIMARY KEY,
    carrier_id  TEXT NOT NULL REFERENCES carriers(id),
    name        TEXT NOT NULL,
    created_at  DATETIME,
    ref_counts  BLOB NOT NULL     -- JSON с ref_counts на момент снимка
);

-- Индексы
CREATE INDEX idx_file_blocks_file ON file_blocks(file_id);
CREATE INDEX idx_file_blocks_block ON file_blocks(block_id);
CREATE INDEX idx_block_copies_block ON block_copies(block_id);
CREATE INDEX idx_block_copies_carrier ON block_copies(carrier_id);
CREATE INDEX idx_files_path ON files(path);
CREATE INDEX idx_blocks_ref ON blocks(ref_count);
```

## Операции

### Запись файла

```
1. Принять файл от клиента
2. Определить размер блока:
   - Если у носителя есть block_size → использовать его
   - Иначе использовать глобальный block_size (config.yaml)
3. Разбить на блоки (размер из шага 2)
4. Для каждого блока:
   a. Вычислить SHA-256 хеш
   b. Если блок уже есть в blocks → ref_count++
   c. Если нового:
      - Для каждого носителя (replicas раз):
        - Выбрать носитель (round-robin)
        - Загрузить через MTProto
        - Сохранить метаданные
5. Вернуть file_id клиенту
```

### Чтение файла

```
1. Найти file_id по path в SQLite
2. Получить список блоков через file_blocks
3. Для каждого блока:
   a. Найти копию в block_copies (любой носитель)
   b. Скачать через MTProto
4. Собрать файл из блоков
5. Вернуть клиенту
```

### Удаление файла

```
1. Найти file_id по path
2. Для каждого блока в file_blocks:
   a. Уменьшить ref_count в blocks
   b. Если ref_count == 0:
      - Удалить все копии из block_copies
      - Удалить сообщения из чатов
      - Удалить запись из blocks
3. Удалить file_blocks и files
```

### Создание снимка

```
1. Выбрать носитель
2. Записать текущий ref_count для всех блоков
3. Сохранить в snapshots
4. Пометить носитель как 'snapshot'
```

## Rate Limiting

```go
type RateLimiter struct {
    global   *rate.Limiter  // 30 req/s глобально
    perChan  *rate.Limiter  // 1 req/s на носитель (запись)
    burst    int
}
```

## Конфигурация

```yaml
# config.yaml
telegram:
  api_id: 12345
  api_hash: "your_hash"
  phone: "+79001234567"
  
storage:
  raid_level: "raid1"  #raid1 или raid10
  replicas: 2          # количество копий (для RAID 1)
  stripe_size: 536870912  # 512MB (для RAID 10)
  block_size: 262144    # 256KB (глобальный размер блока для дедупа)
  
  carriers:
    - id: "ch1"
      name: "Основное хранилище"
      chat_id: -1001234567890
      folder_id: null
      max_capacity: 2147483648  # 2GB
      block_size: null           # использовать глобальный (256KB)
    - id: "ch2"
      name: "Бэкап"
      chat_id: -1001234567891
      folder_id: null
      max_capacity: 2147483648
      block_size: 524288        # 512KB (override для этого носителя)
    - id: "ch3"
      name: "Архив"
      chat_id: -1001234567892
      folder_id: null
      max_capacity: 2147483648
      block_size: 1048576       # 1MB (для больших файлов)
  
  cache:
    max_size: 10737418240  # 10GB local cache
    eviction: lru

mount_point: "/mnt/tgcloud"  # FUSE mount point
db_path: "tgcloud.db"
```

## Конфигурация размера блока

Размер блока можно настроить на трех уровнях:

1. **Глобальный** (config.yaml → `storage.block_size`)
   - По умолчанию: 256KB
   - Применяется ко всем носителям, если не переопределен

2. **На носителе** (config.yaml → `storage.carriers[].block_size`)
   - Переопределяет глобальный для этого носителя
   - `null` = использовать глобальный
   - Пример: `block_size: 524288` (512KB) для бэкапа

3. **На файле** (при записи через API)
   - Позволяет задать свой размер блока для конкретного файла
   - Используется для специальных случаев

### Когда менять размер блока

| Размер | Когда использовать |
|--------|-------------------|
| 64KB | Маленькие файлы, максимальный дедуп |
| 256KB | Универсальный (по умолчанию) |
| 512KB | Средние файлы, меньше API-вызовов |
| 1MB | Большие файлы, видео, архивы |

## Платформы

| Платформа | Реализация | Статус |
|-----------|-----------|--------|
| **Все (Telegram)** | **Mini App (Web UI)** | **Phase 4** |
| Linux | FUSE (bazil.org/fuse) | Phase 5 |
| macOS | macFUSE (та же FUSE) | Phase 5 |
| Windows | WinFsp | Phase 5 |
| Android | Нативный (gomobile) | Позже |
| iOS | Нативный (gomobile) | Позже |

**Рекомендация**: Начать с Telegram Mini App — это даст доступ со всех платформ (macOS, Windows, Linux, iOS, Android) без установки дополнительного ПО.

## Фазы разработки

### Phase 1: Ядро (MVP)
- [ ] MTProto авторизация
- [ ] Загрузка/скачивание файлов через каналы
- [ ] Блочный дедуп (256KB)
- [ ] SQLite метаданные
- [ ] Базовый CLI

### Phase 2: RAID 1/10
- [ ] RAID 1 (mirror) логика
- [ ] RAID 10 (stripe + mirror) логика
- [ ] Управление носителями (добавление/удаление)
- [ ] Восстановление при потере носителя

### Phase 3: LVM-подобные фичи
- [ ] Thin provisioning
- [ ] Snapshot
- [ ] Health check + auto-switch

### Phase 4: Telegram Mini App
- [ ] Web API (REST / WebSocket)
- [ ] Авторизация через Telegram Login Widget
- [ ] Frontend: файловый браузер
- [ ] Загрузка/скачивание файлов через браузер
- [ ] Прогресс загрузки
- [ ] Превью изображений

### Phase 5: Файловая система
- [ ] FUSE mount (Linux/macOS)
- [ ] READ/WRITE/LS/DELETE операции
- [ ] Кэширование

### Phase 6: Multi-client
- [ ] Синхронизация метаданных
- [ ] Конкурентный доступ
- [ ] Lock mechanism
