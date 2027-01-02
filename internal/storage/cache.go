package storage

import (
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite"

	"github.com/Annezx/TelegramGO/internal/domain"
)

// UpdateState persists MTProto pts/qts/date/seq checkpoints for offline gap recovery.
type UpdateState struct {
	PTS  int
	QTS  int
	Date int
	Seq  int
}

const (
	maxCachedMessagePeers = 32
	mediaTouchInterval    = 30 * time.Second
)

type mediaCacheEntry struct {
	path        string
	lastTouched time.Time
}

// AccountCache is a per-account pure-Go SQLite database (accounts/<id>/cache.db)
// providing instant zero-blank-screen startup/switching, peer AccessHash caching,
// FTS5 + CJK full-text message search, update state checkpoints, and media LRU tracking.
type AccountCache struct {
	mu         sync.Mutex
	accountDir string
	mediaDir   string
	db         *sql.DB

	dialogsLoaded  bool
	dialogsCache   []domain.Dialog
	messagesCache  map[string][]domain.Message
	messagesOrder  []string
	draftsCache    map[string]string
	draftsLoaded   map[string]bool
	lastPeerLoaded bool
	lastPeer       domain.PeerKey
	mediaIndex     map[string]mediaCacheEntry
}

// OpenAccountCache initializes or migrates accounts/<id>/cache.db.
func OpenAccountCache(accountDir string) (*AccountCache, error) {
	mediaDir := filepath.Join(accountDir, "media")
	if err := os.MkdirAll(mediaDir, 0o700); err != nil {
		return nil, err
	}

	dbPath := filepath.Join(accountDir, "cache.db")
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, err
	}
	// Single connection eliminates SQLITE_BUSY contention inside an embedded desktop client.
	db.SetMaxOpenConns(1)

	c := &AccountCache{
		accountDir:    accountDir,
		mediaDir:      mediaDir,
		db:            db,
		messagesCache: make(map[string][]domain.Message, 16),
		draftsCache:   make(map[string]string, 16),
		draftsLoaded:  make(map[string]bool, 16),
		mediaIndex:    make(map[string]mediaCacheEntry, 64),
	}
	if err := c.migrate(); err != nil {
		_ = db.Close()
		return nil, err
	}
	return c, nil
}

// MediaDir returns the per-account isolated disk directory for downloaded media files.
func (c *AccountCache) MediaDir() string {
	return c.mediaDir
}

// Close flushes WAL and closes the SQLite handle cleanly (required before deleting account dir on Windows).
func (c *AccountCache) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.resetMemCachesLocked()
	if c.db == nil {
		return nil
	}
	err := c.db.Close()
	c.db = nil
	return err
}

func (c *AccountCache) resetMemCachesLocked() {
	c.dialogsLoaded = false
	c.dialogsCache = nil
	c.messagesCache = make(map[string][]domain.Message, 16)
	c.messagesOrder = nil
	c.draftsCache = make(map[string]string, 16)
	c.draftsLoaded = make(map[string]bool, 16)
	c.lastPeerLoaded = false
	c.lastPeer = domain.PeerKey{}
	c.mediaIndex = make(map[string]mediaCacheEntry, 64)
}

func cloneDialogs(in []domain.Dialog) []domain.Dialog {
	if in == nil {
		return nil
	}
	out := make([]domain.Dialog, len(in))
	copy(out, in)
	return out
}

func cloneMessages(in []domain.Message) []domain.Message {
	if in == nil {
		return nil
	}
	out := make([]domain.Message, len(in))
	copy(out, in)
	for i := range out {
		if out[i].Media != nil {
			cp := *out[i].Media
			out[i].Media = &cp
		}
	}
	return out
}

func (c *AccountCache) resolveDialogsMem(in []domain.Dialog) []domain.Dialog {
	out := cloneDialogs(in)
	for i := range out {
		if out[i].AvatarLocalPath != "" {
			out[i].AvatarLocalPath = c.ResolveMediaPath(out[i].AvatarLocalPath)
		}
	}
	return out
}

func (c *AccountCache) resolveMessagesMem(in []domain.Message) []domain.Message {
	out := cloneMessages(in)
	for i := range out {
		if out[i].Media != nil {
			if out[i].Media.LocalPath != "" {
				out[i].Media.LocalPath = c.ResolveMediaPath(out[i].Media.LocalPath)
			}
			if out[i].Media.ThumbLocalPath != "" {
				out[i].Media.ThumbLocalPath = c.ResolveMediaPath(out[i].Media.ThumbLocalPath)
			}
		}
		if out[i].SenderAvatarLocalPath != "" {
			out[i].SenderAvatarLocalPath = c.ResolveMediaPath(out[i].SenderAvatarLocalPath)
		}
	}
	return out
}

func (c *AccountCache) putMessagesMemLocked(pk string, msgs []domain.Message) {
	if c.messagesCache == nil {
		c.messagesCache = make(map[string][]domain.Message, 16)
	}
	c.messagesCache[pk] = cloneMessages(msgs)
	// Move pk to end (most recently used).
	for i, existing := range c.messagesOrder {
		if existing == pk {
			c.messagesOrder = append(c.messagesOrder[:i], c.messagesOrder[i+1:]...)
			break
		}
	}
	c.messagesOrder = append(c.messagesOrder, pk)
	for len(c.messagesOrder) > maxCachedMessagePeers {
		evict := c.messagesOrder[0]
		c.messagesOrder = c.messagesOrder[1:]
		delete(c.messagesCache, evict)
	}
}

func (c *AccountCache) migrate() error {
	stmts := []string{
		`PRAGMA journal_mode=WAL;`,
		`PRAGMA synchronous=NORMAL;`,
		`PRAGMA busy_timeout=5000;`,
		`CREATE TABLE IF NOT EXISTS peers (
			peer_key TEXT PRIMARY KEY,
			peer_type TEXT NOT NULL,
			peer_id INTEGER NOT NULL,
			access_hash INTEGER NOT NULL DEFAULT 0,
			title TEXT NOT NULL DEFAULT '',
			username TEXT NOT NULL DEFAULT '',
			avatar_path TEXT NOT NULL DEFAULT '',
			updated_at INTEGER NOT NULL DEFAULT 0
		);`,
		`CREATE TABLE IF NOT EXISTS dialogs (
			peer_key TEXT PRIMARY KEY,
			payload_json TEXT NOT NULL,
			is_pinned INTEGER NOT NULL DEFAULT 0,
			pinned_order INTEGER NOT NULL DEFAULT 0,
			last_msg_ns INTEGER NOT NULL DEFAULT 0
		);`,
		`CREATE TABLE IF NOT EXISTS messages (
			peer_key TEXT NOT NULL,
			stable_key INTEGER NOT NULL,
			msg_id INTEGER NOT NULL,
			sender_name TEXT NOT NULL DEFAULT '',
			text TEXT NOT NULL DEFAULT '',
			date_ns INTEGER NOT NULL DEFAULT 0,
			payload_json TEXT NOT NULL,
			PRIMARY KEY (peer_key, stable_key)
		);`,
		`CREATE INDEX IF NOT EXISTS idx_messages_peer_date ON messages(peer_key, date_ns, msg_id);`,
		`CREATE VIRTUAL TABLE IF NOT EXISTS messages_fts USING fts5(
			peer_key UNINDEXED,
			stable_key UNINDEXED,
			sender_name,
			text
		);`,
		`CREATE TABLE IF NOT EXISTS drafts (
			peer_key TEXT PRIMARY KEY,
			text TEXT NOT NULL
		);`,
		`CREATE TABLE IF NOT EXISTS update_state (
			key TEXT PRIMARY KEY,
			pts INTEGER NOT NULL DEFAULT 0,
			qts INTEGER NOT NULL DEFAULT 0,
			date INTEGER NOT NULL DEFAULT 0,
			seq INTEGER NOT NULL DEFAULT 0
		);`,
		`CREATE TABLE IF NOT EXISTS media_files (
			file_key TEXT PRIMARY KEY,
			local_path TEXT NOT NULL,
			mime_type TEXT NOT NULL DEFAULT '',
			size_bytes INTEGER NOT NULL DEFAULT 0,
			last_accessed_at INTEGER NOT NULL DEFAULT 0
		);`,
		`CREATE TABLE IF NOT EXISTS account_meta (
			key TEXT PRIMARY KEY,
			value TEXT NOT NULL
		);`,
	}
	for _, stmt := range stmts {
		if _, err := c.db.Exec(stmt); err != nil {
			return err
		}
	}
	return nil
}

// Dialogs returns cached dialogs sorted by pinned order then most recent message timestamp.
func (c *AccountCache) Dialogs() []domain.Dialog {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.db == nil {
		return nil
	}
	if c.dialogsLoaded {
		return cloneDialogs(c.dialogsCache)
	}
	rows, err := c.db.Query(`SELECT payload_json FROM dialogs ORDER BY is_pinned DESC, pinned_order ASC, last_msg_ns DESC`)
	if err != nil {
		return nil
	}
	defer rows.Close()

	var out []domain.Dialog
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			continue
		}
		var d domain.Dialog
		if err := json.Unmarshal([]byte(raw), &d); err == nil {
			if d.AvatarLocalPath != "" {
				d.AvatarLocalPath = c.ResolveMediaPath(d.AvatarLocalPath)
			}
			out = append(out, d)
		}
	}
	c.dialogsCache = cloneDialogs(out)
	c.dialogsLoaded = true
	return out
}

// SaveDialogs atomically replaces cached dialogs and updates peer AccessHash records.
func (c *AccountCache) SaveDialogs(dialogs []domain.Dialog) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.db == nil {
		return nil
	}
	tx, err := c.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.Exec(`DELETE FROM dialogs`); err != nil {
		return err
	}
	insertDlg, err := tx.Prepare(`INSERT INTO dialogs(peer_key, payload_json, is_pinned, pinned_order, last_msg_ns) VALUES (?, ?, ?, ?, ?)`)
	if err != nil {
		return err
	}
	defer insertDlg.Close()
	upsertPeer, err := tx.Prepare(
		`INSERT INTO peers(peer_key, peer_type, peer_id, access_hash, title, username, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?)
		 ON CONFLICT(peer_key) DO UPDATE SET
		   access_hash = CASE WHEN excluded.access_hash != 0 THEN excluded.access_hash ELSE peers.access_hash END,
		   title = CASE WHEN excluded.title != '' THEN excluded.title ELSE peers.title END,
		   username = CASE WHEN excluded.username != '' THEN excluded.username ELSE peers.username END,
		   updated_at = excluded.updated_at`,
	)
	if err != nil {
		return err
	}
	defer upsertPeer.Close()

	now := time.Now().Unix()
	for _, d := range dialogs {
		raw, err := json.Marshal(d)
		if err != nil {
			continue
		}
		pinned := 0
		if d.IsPinned {
			pinned = 1
		}
		if _, err := insertDlg.Exec(d.Peer.String(), string(raw), pinned, d.PinnedOrder, d.LastMessageAt.UnixNano()); err != nil {
			return err
		}
		if !d.Peer.IsZero() {
			_, _ = upsertPeer.Exec(d.Peer.String(), string(d.Peer.Type), d.Peer.ID, d.AccessHash, d.Title, d.Username, now)
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	c.dialogsCache = c.resolveDialogsMem(dialogs)
	c.dialogsLoaded = true
	return nil
}

// Messages returns cached messages for a peer ordered chronologically.
func (c *AccountCache) Messages(peer domain.PeerKey) []domain.Message {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.db == nil || peer.IsZero() {
		return nil
	}
	pk := peer.String()
	if cached, ok := c.messagesCache[pk]; ok {
		return cloneMessages(cached)
	}
	rows, err := c.db.Query(
		`SELECT payload_json FROM messages WHERE peer_key = ? ORDER BY date_ns ASC, msg_id ASC, stable_key ASC`,
		pk,
	)
	if err != nil {
		return nil
	}
	defer rows.Close()

	var out []domain.Message
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			continue
		}
		var m domain.Message
		if err := json.Unmarshal([]byte(raw), &m); err == nil {
			if m.Media != nil {
				if m.Media.LocalPath != "" {
					m.Media.LocalPath = c.ResolveMediaPath(m.Media.LocalPath)
				}
				if m.Media.ThumbLocalPath != "" {
					m.Media.ThumbLocalPath = c.ResolveMediaPath(m.Media.ThumbLocalPath)
				}
			}
			if m.SenderAvatarLocalPath != "" {
				m.SenderAvatarLocalPath = c.ResolveMediaPath(m.SenderAvatarLocalPath)
			}
			out = append(out, m)
		}
	}
	c.putMessagesMemLocked(pk, out)
	return out
}

// SaveMessages atomically replaces cached messages for one peer and refreshes its FTS5 index.
func (c *AccountCache) SaveMessages(peer domain.PeerKey, msgs []domain.Message) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.db == nil || peer.IsZero() {
		return nil
	}
	tx, err := c.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	pk := peer.String()
	if _, err := tx.Exec(`DELETE FROM messages WHERE peer_key = ?`, pk); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM messages_fts WHERE peer_key = ?`, pk); err != nil {
		return err
	}
	insertMsg, err := tx.Prepare(
		`INSERT OR REPLACE INTO messages(peer_key, stable_key, msg_id, sender_name, text, date_ns, payload_json)
		 VALUES (?, ?, ?, ?, ?, ?, ?)`,
	)
	if err != nil {
		return err
	}
	defer insertMsg.Close()
	insertFTS, err := tx.Prepare(
		`INSERT INTO messages_fts(peer_key, stable_key, sender_name, text) VALUES (?, ?, ?, ?)`,
	)
	if err != nil {
		return err
	}
	defer insertFTS.Close()

	for _, m := range msgs {
		raw, err := json.Marshal(m)
		if err != nil {
			continue
		}
		sk := m.StableKey()
		if _, err := insertMsg.Exec(pk, sk, m.ID, m.SenderName, m.Text, m.Date.UnixNano(), string(raw)); err != nil {
			return err
		}
		if _, err := insertFTS.Exec(pk, sk, m.SenderName, m.Text); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	c.putMessagesMemLocked(pk, c.resolveMessagesMem(msgs))
	return nil
}

// SearchMessages searches cached messages inside a peer (or across all peers if peer.IsZero())
// using SQLite FTS5 combined with substring matching for seamless CJK support.
func (c *AccountCache) SearchMessages(peer domain.PeerKey, query string, limit int) []domain.Message {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.db == nil {
		return nil
	}
	q := strings.TrimSpace(query)
	if q == "" {
		return nil
	}
	if limit <= 0 {
		limit = 100
	}

	likePattern := "%" + q + "%"
	ftsQuery := buildFTSQuery(q)

	var (
		rows *sql.Rows
		err  error
	)
	if !peer.IsZero() {
		pk := peer.String()
		if ftsQuery != "" {
			rows, err = c.db.Query(
				`SELECT m.payload_json FROM messages m
				 WHERE m.peer_key = ? AND (
				   m.stable_key IN (SELECT stable_key FROM messages_fts WHERE peer_key = ? AND messages_fts MATCH ?)
				   OR m.text LIKE ? OR m.sender_name LIKE ?
				 )
				 ORDER BY m.date_ns ASC, m.msg_id ASC
				 LIMIT ?`,
				pk, pk, ftsQuery, likePattern, likePattern, limit,
			)
		} else {
			rows, err = c.db.Query(
				`SELECT payload_json FROM messages
				 WHERE peer_key = ? AND (text LIKE ? OR sender_name LIKE ?)
				 ORDER BY date_ns ASC, msg_id ASC
				 LIMIT ?`,
				pk, likePattern, likePattern, limit,
			)
		}
	} else {
		if ftsQuery != "" {
			rows, err = c.db.Query(
				`SELECT m.payload_json FROM messages m
				 WHERE (
				   EXISTS (SELECT 1 FROM messages_fts f WHERE f.peer_key = m.peer_key AND f.stable_key = m.stable_key AND messages_fts MATCH ?)
				   OR m.text LIKE ? OR m.sender_name LIKE ?
				 )
				 ORDER BY m.date_ns DESC
				 LIMIT ?`,
				ftsQuery, likePattern, likePattern, limit,
			)
		} else {
			rows, err = c.db.Query(
				`SELECT payload_json FROM messages
				 WHERE text LIKE ? OR sender_name LIKE ?
				 ORDER BY date_ns DESC
				 LIMIT ?`,
				likePattern, likePattern, limit,
			)
		}
	}
	if err != nil {
		return nil
	}
	defer rows.Close()

	var out []domain.Message
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			continue
		}
		var m domain.Message
		if err := json.Unmarshal([]byte(raw), &m); err == nil {
			out = append(out, m)
		}
	}
	return out
}

func buildFTSQuery(q string) string {
	fields := strings.Fields(q)
	if len(fields) == 0 {
		return ""
	}
	parts := make([]string, 0, len(fields))
	for _, f := range fields {
		clean := strings.ReplaceAll(f, `"`, "")
		if clean == "" {
			continue
		}
		parts = append(parts, `"`+clean+`"*`)
	}
	return strings.Join(parts, " ")
}

// Draft returns the saved draft text for a peer.
func (c *AccountCache) Draft(peer domain.PeerKey) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.db == nil || peer.IsZero() {
		return ""
	}
	pk := peer.String()
	if c.draftsLoaded[pk] {
		return c.draftsCache[pk]
	}
	var text string
	_ = c.db.QueryRow(`SELECT text FROM drafts WHERE peer_key = ?`, pk).Scan(&text)
	if c.draftsCache == nil {
		c.draftsCache = make(map[string]string, 16)
		c.draftsLoaded = make(map[string]bool, 16)
	}
	c.draftsCache[pk] = text
	c.draftsLoaded[pk] = true
	return text
}

// SaveDraft persists draft text for a peer.
func (c *AccountCache) SaveDraft(peer domain.PeerKey, text string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.db == nil || peer.IsZero() {
		return nil
	}
	pk := peer.String()
	if c.draftsLoaded[pk] && c.draftsCache[pk] == text {
		return nil
	}
	var err error
	if text == "" {
		_, err = c.db.Exec(`DELETE FROM drafts WHERE peer_key = ?`, pk)
	} else {
		_, err = c.db.Exec(
			`INSERT INTO drafts(peer_key, text) VALUES (?, ?) ON CONFLICT(peer_key) DO UPDATE SET text = excluded.text`,
			pk, text,
		)
	}
	if err == nil {
		if c.draftsCache == nil {
			c.draftsCache = make(map[string]string, 16)
			c.draftsLoaded = make(map[string]bool, 16)
		}
		c.draftsCache[pk] = text
		c.draftsLoaded[pk] = true
	}
	return err
}

// LastPeer returns the last opened peer in this account.
func (c *AccountCache) LastPeer() domain.PeerKey {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.db == nil {
		return domain.PeerKey{}
	}
	if c.lastPeerLoaded {
		return c.lastPeer
	}
	var raw string
	if err := c.db.QueryRow(`SELECT value FROM account_meta WHERE key = 'last_peer'`).Scan(&raw); err != nil || raw == "" {
		c.lastPeer = domain.PeerKey{}
		c.lastPeerLoaded = true
		return domain.PeerKey{}
	}
	var pk domain.PeerKey
	_ = json.Unmarshal([]byte(raw), &pk)
	c.lastPeer = pk
	c.lastPeerLoaded = true
	return pk
}

// SaveLastPeer records the last opened peer for restoring context on account switch.
func (c *AccountCache) SaveLastPeer(peer domain.PeerKey) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.db == nil {
		return nil
	}
	if c.lastPeerLoaded && c.lastPeer == peer {
		return nil
	}
	raw, err := json.Marshal(peer)
	if err != nil {
		return err
	}
	_, err = c.db.Exec(
		`INSERT INTO account_meta(key, value) VALUES ('last_peer', ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`,
		string(raw),
	)
	if err == nil {
		c.lastPeer = peer
		c.lastPeerLoaded = true
	}
	return err
}

// DialogFilters returns cached Telegram chat folders for this account (nil if none saved).
func (c *AccountCache) DialogFilters() []domain.DialogFilter {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.db == nil {
		return nil
	}
	var raw string
	if err := c.db.QueryRow(`SELECT value FROM account_meta WHERE key = 'dialog_filters'`).Scan(&raw); err != nil || raw == "" {
		return nil
	}
	var filters []domain.DialogFilter
	if err := json.Unmarshal([]byte(raw), &filters); err != nil {
		return nil
	}
	return filters
}

// SaveDialogFilters persists synced Telegram chat folders in SQLite for instant hydration on switch/restart.
func (c *AccountCache) SaveDialogFilters(filters []domain.DialogFilter) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.db == nil {
		return nil
	}
	raw, err := json.Marshal(filters)
	if err != nil {
		return err
	}
	_, err = c.db.Exec(
		`INSERT INTO account_meta(key, value) VALUES ('dialog_filters', ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`,
		string(raw),
	)
	return err
}

// PeerAccessHash returns a cached AccessHash for a peer (0 if unknown).
func (c *AccountCache) PeerAccessHash(peer domain.PeerKey) int64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.db == nil || peer.IsZero() {
		return 0
	}
	var hash int64
	_ = c.db.QueryRow(`SELECT access_hash FROM peers WHERE peer_key = ?`, peer.String()).Scan(&hash)
	return hash
}

// PeerUsername returns a cached public @username for a peer (empty if unknown).
func (c *AccountCache) PeerUsername(peer domain.PeerKey) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.db == nil || peer.IsZero() {
		return ""
	}
	var username string
	_ = c.db.QueryRow(`SELECT username FROM peers WHERE peer_key = ?`, peer.String()).Scan(&username)
	return strings.TrimSpace(username)
}

// SavePeerAccessHash persists a verified (non-Min) peer AccessHash/title/username into SQLite
// so channels and users learned outside the top dialogs survive restarts without losing AccessHash.
func (c *AccountCache) SavePeerAccessHash(peer domain.PeerKey, accessHash int64, title string, username string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.db == nil || peer.IsZero() || (accessHash == 0 && title == "" && username == "") {
		return nil
	}
	_, err := c.db.Exec(
		`INSERT INTO peers(peer_key, peer_type, peer_id, access_hash, title, username, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?)
		 ON CONFLICT(peer_key) DO UPDATE SET
		   access_hash = CASE WHEN excluded.access_hash != 0 THEN excluded.access_hash ELSE peers.access_hash END,
		   title = CASE WHEN excluded.title != '' THEN excluded.title ELSE peers.title END,
		   username = CASE WHEN excluded.username != '' THEN excluded.username ELSE peers.username END,
		   updated_at = excluded.updated_at`,
		peer.String(), string(peer.Type), peer.ID, accessHash, title, strings.TrimPrefix(strings.TrimSpace(username), "@"), time.Now().Unix(),
	)
	return err
}

// MediaSourceRef identifies a cached message that contains a specific Telegram FileID,
// mirroring Telegram's official FileId -> FileSource multi-source FileReference recovery table.
type MediaSourceRef struct {
	Peer  domain.PeerKey
	MsgID int64
	Media domain.MediaAttachment
}

// FindMediaSourcesByFileID searches cached messages across all chats for messages containing fileID,
// ordered newest-first so fresher FileReferences and alternate message sources are tried first.
func (c *AccountCache) FindMediaSourcesByFileID(fileID int64, limit int) []MediaSourceRef {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.db == nil || fileID == 0 {
		return nil
	}
	if limit <= 0 {
		limit = 8
	}
	scanLimit := limit * 4
	if scanLimit < 32 {
		scanLimit = 32
	}
	pattern := `%"file_id":` + strconv.FormatInt(fileID, 10) + `%`
	rows, err := c.db.Query(
		`SELECT payload_json FROM messages WHERE msg_id > 0 AND payload_json LIKE ? ORDER BY date_ns DESC, msg_id DESC LIMIT ?`,
		pattern, scanLimit,
	)
	if err != nil {
		return nil
	}
	defer rows.Close()

	type sourceKey struct {
		peer  domain.PeerKey
		msgID int64
	}
	seen := make(map[sourceKey]bool, limit)
	out := make([]MediaSourceRef, 0, limit)
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			continue
		}
		var m domain.Message
		if err := json.Unmarshal([]byte(raw), &m); err != nil {
			continue
		}
		if m.ID <= 0 || m.Peer.IsZero() || m.Media == nil || m.Media.FileID != fileID {
			continue
		}
		sk := sourceKey{peer: m.Peer, msgID: m.ID}
		if seen[sk] {
			continue
		}
		seen[sk] = true
		mc := *m.Media
		if len(m.Media.FileReference) > 0 {
			mc.FileReference = append([]byte(nil), m.Media.FileReference...)
		}
		out = append(out, MediaSourceRef{
			Peer:  m.Peer,
			MsgID: m.ID,
			Media: mc,
		})
		if len(out) >= limit {
			break
		}
	}
	return out
}

// SaveUpdateState persists an MTProto update checkpoint (key = "global" or "channel:<id>").
func (c *AccountCache) SaveUpdateState(key string, st UpdateState) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.db == nil || key == "" {
		return nil
	}
	_, err := c.db.Exec(
		`INSERT INTO update_state(key, pts, qts, date, seq) VALUES (?, ?, ?, ?, ?)
		 ON CONFLICT(key) DO UPDATE SET pts=excluded.pts, qts=excluded.qts, date=excluded.date, seq=excluded.seq`,
		key, st.PTS, st.QTS, st.Date, st.Seq,
	)
	return err
}

// LoadUpdateState loads a stored MTProto update checkpoint.
func (c *AccountCache) LoadUpdateState(key string) (UpdateState, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.db == nil || key == "" {
		return UpdateState{}, false
	}
	var st UpdateState
	err := c.db.QueryRow(`SELECT pts, qts, date, seq FROM update_state WHERE key = ?`, key).
		Scan(&st.PTS, &st.QTS, &st.Date, &st.Seq)
	if err != nil {
		return UpdateState{}, false
	}
	return st, true
}

// LookupMedia returns the local file path if the media file exists on disk and refreshes its LRU timestamp.
func (c *AccountCache) LookupMedia(fileKey string) (string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.db == nil || fileKey == "" {
		return "", false
	}
	now := time.Now()
	if entry, ok := c.mediaIndex[fileKey]; ok {
		if regularFileExists(entry.path) {
			if now.Sub(entry.lastTouched) >= mediaTouchInterval {
				_, _ = c.db.Exec(`UPDATE media_files SET last_accessed_at = ? WHERE file_key = ?`, now.UnixNano(), fileKey)
				entry.lastTouched = now
				c.mediaIndex[fileKey] = entry
			}
			return entry.path, true
		}
		resolved := c.ResolveMediaPath(entry.path)
		if resolved == "" {
			delete(c.mediaIndex, fileKey)
			_, _ = c.db.Exec(`DELETE FROM media_files WHERE file_key = ?`, fileKey)
			return "", false
		}
		_, _ = c.db.Exec(`UPDATE media_files SET local_path = ?, last_accessed_at = ? WHERE file_key = ?`,
			resolved, now.UnixNano(), fileKey)
		c.mediaIndex[fileKey] = mediaCacheEntry{path: resolved, lastTouched: now}
		return resolved, true
	}

	var localPath string
	if err := c.db.QueryRow(`SELECT local_path FROM media_files WHERE file_key = ?`, fileKey).Scan(&localPath); err != nil || localPath == "" {
		return "", false
	}
	resolved := c.ResolveMediaPath(localPath)
	if resolved == "" {
		_, _ = c.db.Exec(`DELETE FROM media_files WHERE file_key = ?`, fileKey)
		return "", false
	}
	if resolved != localPath {
		_, _ = c.db.Exec(`UPDATE media_files SET local_path = ?, last_accessed_at = ? WHERE file_key = ?`,
			resolved, now.UnixNano(), fileKey)
		c.mediaIndex[fileKey] = mediaCacheEntry{path: resolved, lastTouched: now}
		return resolved, true
	}
	c.mediaIndex[fileKey] = mediaCacheEntry{path: localPath, lastTouched: now}
	return localPath, true
}

// PutMedia records a downloaded media file in the SQLite LRU index.
func (c *AccountCache) PutMedia(fileKey, localPath, mimeType string, sizeBytes int64) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.db == nil || fileKey == "" || localPath == "" {
		return nil
	}
	now := time.Now()
	_, err := c.db.Exec(
		`INSERT INTO media_files(file_key, local_path, mime_type, size_bytes, last_accessed_at)
		 VALUES (?, ?, ?, ?, ?)
		 ON CONFLICT(file_key) DO UPDATE SET
		   local_path = excluded.local_path,
		   mime_type = excluded.mime_type,
		   size_bytes = excluded.size_bytes,
		   last_accessed_at = excluded.last_accessed_at`,
		fileKey, localPath, mimeType, sizeBytes, now.UnixNano(),
	)
	if err == nil {
		c.mediaIndex[fileKey] = mediaCacheEntry{path: localPath, lastTouched: now}
	}
	return err
}

// PruneMediaLRU removes least-recently-used cached files from disk when total bytes exceed maxBytes.
func (c *AccountCache) PruneMediaLRU(maxBytes int64) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.db == nil || maxBytes <= 0 {
		return nil
	}
	rows, err := c.db.Query(`SELECT file_key, local_path, size_bytes FROM media_files ORDER BY last_accessed_at DESC`)
	if err != nil {
		return err
	}
	type entry struct {
		key  string
		path string
		size int64
	}
	var all []entry
	for rows.Next() {
		var e entry
		if err := rows.Scan(&e.key, &e.path, &e.size); err == nil {
			all = append(all, e)
		}
	}
	rows.Close()

	var total int64
	for _, e := range all {
		total += e.size
		if total > maxBytes {
			_ = os.Remove(e.path)
			_, _ = c.db.Exec(`DELETE FROM media_files WHERE file_key = ?`, e.key)
			delete(c.mediaIndex, e.key)
		}
	}
	return nil
}

// CacheStats summarizes disk usage for an account's local media cache directory and SQLite database.
type CacheStats struct {
	MediaBytes int64
	MediaFiles int
	DBBytes    int64
}

// WalkMediaDirStats calculates total byte size and regular file count inside a media cache directory.
func WalkMediaDirStats(mediaDir string) (totalBytes int64, fileCount int) {
	if mediaDir == "" {
		return 0, 0
	}
	_ = filepath.WalkDir(mediaDir, func(_ string, d os.DirEntry, err error) error {
		if err != nil || d == nil || d.IsDir() {
			return nil
		}
		if info, ierr := d.Info(); ierr == nil && info.Mode().IsRegular() {
			totalBytes += info.Size()
			fileCount++
		}
		return nil
	})
	return totalBytes, fileCount
}

// ClearMediaDirFiles removes all cached files inside mediaDir while preserving mediaDir itself.
func ClearMediaDirFiles(mediaDir string) (freedBytes int64, removedFiles int, err error) {
	if mediaDir == "" {
		return 0, 0, nil
	}
	entries, rerr := os.ReadDir(mediaDir)
	if rerr != nil {
		if os.IsNotExist(rerr) {
			_ = os.MkdirAll(mediaDir, 0o700)
			return 0, 0, nil
		}
		return 0, 0, rerr
	}
	var firstErr error
	for _, entry := range entries {
		full := filepath.Join(mediaDir, entry.Name())
		if entry.IsDir() {
			subBytes, subFiles := WalkMediaDirStats(full)
			if rmErr := os.RemoveAll(full); rmErr != nil {
				if firstErr == nil {
					firstErr = rmErr
				}
				continue
			}
			freedBytes += subBytes
			removedFiles += subFiles
			continue
		}
		var sz int64
		if info, ierr := entry.Info(); ierr == nil {
			sz = info.Size()
		}
		if rmErr := os.Remove(full); rmErr != nil {
			if firstErr == nil {
				firstErr = rmErr
			}
			continue
		}
		freedBytes += sz
		removedFiles++
	}
	return freedBytes, removedFiles, firstErr
}

// MediaCacheStats reports local media cache file size, file count, and SQLite cache DB size.
func (c *AccountCache) MediaCacheStats() CacheStats {
	c.mu.Lock()
	mediaDir := c.mediaDir
	accountDir := c.accountDir
	c.mu.Unlock()

	mediaBytes, mediaFiles := WalkMediaDirStats(mediaDir)
	var dbBytes int64
	for _, name := range []string{"cache.db", "cache.db-wal", "cache.db-shm"} {
		if info, err := os.Stat(filepath.Join(accountDir, name)); err == nil && !info.IsDir() {
			dbBytes += info.Size()
		}
	}
	return CacheStats{
		MediaBytes: mediaBytes,
		MediaFiles: mediaFiles,
		DBBytes:    dbBytes,
	}
}

// ClearMediaCache deletes all cached media files inside this account's media/ directory, clears the
// media_files LRU index and cached-media path references in dialogs/messages, and compacts cache.db.
// It strictly preserves login sessions, peers.access_hash, drafts, update checkpoints, and any user
// files saved outside mediaDir (such as OS Downloads SavedPath).
func (c *AccountCache) ClearMediaCache() (freedBytes int64, removedFiles int, err error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	freedBytes, removedFiles, removeErr := ClearMediaDirFiles(c.mediaDir)
	if c.db == nil {
		return freedBytes, removedFiles, removeErr
	}

	tx, txErr := c.db.Begin()
	if txErr != nil {
		if removeErr != nil {
			return freedBytes, removedFiles, removeErr
		}
		return freedBytes, removedFiles, txErr
	}
	defer func() { _ = tx.Rollback() }()

	if _, e := tx.Exec(`DELETE FROM media_files`); e != nil {
		return freedBytes, removedFiles, e
	}
	_, _ = tx.Exec(`UPDATE peers SET avatar_path = '' WHERE avatar_path != ''`)

	// Clear cached dialog avatar paths that resided in mediaDir (or no longer exist on disk).
	type dialogRow struct {
		peerKey string
		raw     string
	}
	var dialogRows []dialogRow
	if rows, qerr := tx.Query(`SELECT peer_key, payload_json FROM dialogs`); qerr == nil {
		for rows.Next() {
			var dr dialogRow
			if rows.Scan(&dr.peerKey, &dr.raw) == nil {
				dialogRows = append(dialogRows, dr)
			}
		}
		rows.Close()
	}
	for _, dr := range dialogRows {
		var d domain.Dialog
		if json.Unmarshal([]byte(dr.raw), &d) != nil || d.AvatarLocalPath == "" {
			continue
		}
		if pathInsideDir(d.AvatarLocalPath, c.mediaDir) || !regularFileExists(d.AvatarLocalPath) {
			d.AvatarLocalPath = ""
			if updated, merr := json.Marshal(d); merr == nil {
				_, _ = tx.Exec(`UPDATE dialogs SET payload_json = ? WHERE peer_key = ?`, string(updated), dr.peerKey)
			}
		}
	}

	// Clear cached media/thumbnail paths in messages strictly when they point inside mediaDir,
	// preserving user-saved Downloads files (SavedPath and LocalPath outside mediaDir).
	type msgRow struct {
		peerKey   string
		stableKey int64
		raw       string
	}
	var msgRows []msgRow
	if rows, qerr := tx.Query(`SELECT peer_key, stable_key, payload_json FROM messages`); qerr == nil {
		for rows.Next() {
			var mr msgRow
			if rows.Scan(&mr.peerKey, &mr.stableKey, &mr.raw) == nil {
				msgRows = append(msgRows, mr)
			}
		}
		rows.Close()
	}
	for _, mr := range msgRows {
		var m domain.Message
		if json.Unmarshal([]byte(mr.raw), &m) != nil {
			continue
		}
		changed := false
		if m.SenderAvatarLocalPath != "" && (pathInsideDir(m.SenderAvatarLocalPath, c.mediaDir) || !regularFileExists(m.SenderAvatarLocalPath)) {
			m.SenderAvatarLocalPath = ""
			changed = true
		}
		if m.Media != nil {
			if m.Media.ThumbLocalPath != "" && (pathInsideDir(m.Media.ThumbLocalPath, c.mediaDir) || !regularFileExists(m.Media.ThumbLocalPath)) {
				m.Media.ThumbLocalPath = ""
				changed = true
			}
			if m.Media.LocalPath != "" && pathInsideDir(m.Media.LocalPath, c.mediaDir) {
				m.Media.LocalPath = ""
				if m.Media.SavedPath == "" {
					m.Media.Progress = 0
				}
				changed = true
			}
		}
		if changed {
			if updated, merr := json.Marshal(m); merr == nil {
				_, _ = tx.Exec(
					`UPDATE messages SET payload_json = ? WHERE peer_key = ? AND stable_key = ?`,
					string(updated), mr.peerKey, mr.stableKey,
				)
			}
		}
	}

	if cerr := tx.Commit(); cerr != nil {
		if removeErr != nil {
			return freedBytes, removedFiles, removeErr
		}
		return freedBytes, removedFiles, cerr
	}

	// Invalidate in-memory dialog/message/media caches so subsequent reads reflect cleared paths.
	c.dialogsLoaded = false
	c.dialogsCache = nil
	c.messagesCache = make(map[string][]domain.Message, 16)
	c.messagesOrder = nil
	c.mediaIndex = make(map[string]mediaCacheEntry, 64)

	// Best-effort WAL truncate & SQLite compaction to reclaim freed disk pages.
	_, _ = c.db.Exec(`PRAGMA wal_checkpoint(TRUNCATE);`)
	_, _ = c.db.Exec(`VACUUM;`)

	return freedBytes, removedFiles, removeErr
}

func pathInsideDir(path, dir string) bool {
	if path == "" || dir == "" {
		return false
	}
	absPath, err1 := filepath.Abs(path)
	absDir, err2 := filepath.Abs(dir)
	if err1 != nil || err2 != nil {
		return false
	}
	rel, err := filepath.Rel(absDir, absPath)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

func regularFileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

// ResolveMediaPath returns path if it exists on disk, or relocates it by basename inside
// this account's current media directory (so moving account_data to another drive or
// reinstalling the OS keeps cached avatars and media working). Returns "" if not found.
func (c *AccountCache) ResolveMediaPath(path string) string {
	if path == "" {
		return ""
	}
	if regularFileExists(path) {
		return path
	}
	if c == nil || c.mediaDir == "" {
		return ""
	}
	base := portableBaseName(path)
	if base == "" {
		return ""
	}
	candidate := filepath.Join(c.mediaDir, base)
	if regularFileExists(candidate) {
		return candidate
	}
	return ""
}

func portableBaseName(path string) string {
	p := strings.TrimSpace(path)
	if p == "" {
		return ""
	}
	// Handle both Unix '/' and Windows '\' separators so cross-drive/OS paths resolve cleanly.
	p = strings.ReplaceAll(p, `\`, "/")
	p = strings.TrimRight(p, "/")
	if idx := strings.LastIndexByte(p, '/'); idx >= 0 {
		p = p[idx+1:]
	}
	if p == "" || p == "." || p == ".." {
		return ""
	}
	return p
}
