package ui

import (
	"context"
	"fmt"
	"log"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"syscall"
	"time"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/progress"
	tea "charm.land/bubbletea/v2"
	"charm.land/huh/v2"

	"github.com/mersikovs/GophKeeper/internal/gophkeeper/app"
	"github.com/mersikovs/GophKeeper/internal/gophkeeper/domain"
	"github.com/mersikovs/GophKeeper/internal/shared/fsutil"
	"github.com/mersikovs/GophKeeper/internal/shared/paths"
)

type connStatusMsg struct {
	ok  bool
	err error
}

type autoLockMsg struct {
	gen uint64
}

func autoLockTick(gen uint64, d time.Duration) tea.Cmd {
	return tea.Tick(d, func(time.Time) tea.Msg {
		return autoLockMsg{gen: gen}
	})
}

func checkServer(ctx context.Context, client Remote) tea.Msg {
	if err := ctx.Err(); err != nil {
		return connStatusMsg{ok: false, err: err}
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()

	if err := client.Ping(ctx); err != nil {
		return connStatusMsg{ok: false, err: err}
	}
	return connStatusMsg{ok: true}
}

type keyMap struct {
	Up   key.Binding
	Down key.Binding
}

var keys = keyMap{
	Up:   key.NewBinding(key.WithKeys("up", "k"), key.WithHelp("↑/k", "вверх")),
	Down: key.NewBinding(key.WithKeys("down", "j"), key.WithHelp("↓/j", "вниз")),
}

var menuItems = []string{"Вход", "Регистрация", "Создать файл-запрос", "Импортировать перенос"}

// Init возвращает стартовую команду Bubble Tea — проверку доступности сервера
// через checkServer.
func (m model) Init() tea.Cmd {
	return m.track(func() tea.Msg {
		return checkServer(m.cmdCtx(), m.client)
	})
}

// Run запускает TUI-приложение
func Run(version string, st Store, remote Remote, devices Devices, codec app.Codec) error {
	appDir, err := paths.AppDir()
	if err != nil {
		return fmt.Errorf("ошибка каталога приложения: %w", err)
	}
	logPath := filepath.Join(appDir, "app.log")
	f, err := fsutil.OpenFile(logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		return fmt.Errorf("не удалось открыть журнал приложения: %w", err)
	}
	_ = os.Chmod(logPath, 0600)
	defer func() { _ = f.Close() }()

	log.SetOutput(f)
	log.SetPrefix("app ")

	// Создаём структурированный логгер, выводим в тот же файл
	handler := slog.NewTextHandler(f, &slog.HandlerOptions{
		Level: slog.LevelInfo,
	})
	logger := slog.New(handler)
	slog.SetDefault(logger)

	slog.Info("Start GophKeeper")

	var prog *tea.Program
	m := newModel(version, st, remote, devices, codec)
	defer m.ops.shutdown()
	m.sendProgress = func(percent float64) {
		if prog != nil {
			prog.Send(copyProgressMsg{percent: percent})
		}
	}

	prog = tea.NewProgram(m, tea.WithFilter(quitFilter), tea.WithoutSignalHandler())

	sigCh := make(chan os.Signal, 2)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(sigCh)

	done := make(chan struct{})
	defer close(done)
	go func() {
		for {
			select {
			case <-done:
				return
			case <-sigCh:
				prog.Send(quitSignalMsg{})
			}
		}
	}()

	_, err = prog.Run()
	return err
}

func newModel(version string, st Store, remote Remote, devices Devices, codec app.Codec) model {
	return model{
		screen:       screenMenu,
		version:      version,
		store:        st,
		devices:      devices,
		codec:        codec,
		ops:          newOps(),
		fileDriveIdx: homeDriveIndex(),
		client:       remote,
		progress:     progress.New(progress.WithDefaultBlend(), progress.WithWidth(40)),
	}
}

// Update обрабатывает сообщения Bubble Tea
func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if _, ok := msg.(tea.KeyPressMsg); ok && m.loggedIn {
		m.lastActivity = time.Now()
	}

	if next, cmd, handled := m.handleMsg(msg); handled {
		return next, cmd
	}

	if keyMsg, ok := msg.(tea.KeyPressMsg); ok {
		next, cmd, handled := m.handleKey(keyMsg)
		m = next
		if handled {
			return m, cmd
		}
	}

	if m.form != nil {
		form, cmd := m.form.Update(msg)
		if f, ok := form.(*huh.Form); ok {
			m.form = f
		}

		if m.form.State == huh.StateCompleted {
			if next, doneCmd, handled := m.handleCompletedForm(); handled {
				return next, doneCmd
			}
		}
		return m, cmd
	}
	return m, nil
}

type quitRequestMsg struct{}

type quitSignalMsg struct{}

func quitFilter(m tea.Model, msg tea.Msg) tea.Msg {
	if _, ok := msg.(tea.QuitMsg); !ok {
		return msg
	}

	model := m.(model)
	if model.quitting {
		return msg
	}

	return quitRequestMsg{}
}

func (m *model) startNotice(kind string) tea.Cmd {
	m.noticeKind = kind
	m.noticeSeconds = 10
	return noticeTick()
}

func (m model) filePickerZoomed() bool {
	if m.form == nil {
		return false
	}
	fp, ok := m.form.GetFocusedField().(*huh.FilePicker)
	return ok && fp.Zoom()
}

func (m model) parseMetaCount() int {
	count, _ := strconv.Atoi(m.form.GetString("meta_count"))
	if count < 0 {
		return 0
	}
	if count > 5 {
		return 5
	}
	return count
}

const (
	defaultListPageSize = 15
	minListPageSize     = 5
)

func (m model) entriesPageSize() int {
	if m.height <= 0 {
		return defaultListPageSize
	}
	return max(m.height-12, minListPageSize)
}

func (m model) activityPageSize() int {
	if m.height <= 0 {
		return defaultListPageSize
	}
	return max(m.height-6, minListPageSize)
}

func (m *model) clampEntryOffset() {
	n := len(m.entries)
	if n == 0 {
		m.entryCursor = 0
		m.entriesOffset = 0
		return
	}
	m.entryCursor = min(max(m.entryCursor, 0), n-1)
	page := min(m.entriesPageSize(), n)
	if m.entryCursor < m.entriesOffset {
		m.entriesOffset = m.entryCursor
	}
	if m.entryCursor >= m.entriesOffset+page {
		m.entriesOffset = m.entryCursor - page + 1
	}
	m.entriesOffset = min(max(m.entriesOffset, 0), n-page)
}

func (m *model) clampActivityOffset() {
	n := len(m.activities)
	page := m.activityPageSize()
	if n <= page {
		m.activitiesOffset = 0
		return
	}
	m.activitiesOffset = min(max(m.activitiesOffset, 0), n-page)
}

func (m *model) clampDeviceCursor() {
	n := len(m.deviceList)
	if n == 0 {
		m.deviceCursor = 0
		return
	}
	m.deviceCursor = min(max(m.deviceCursor, 0), n-1)
}

func (m model) findEntryMeta(id int64) map[string]string {
	for _, e := range m.entries {
		if e.ID == id {
			if e.Metadata == nil {
				return map[string]string{}
			}
			return e.Metadata
		}
	}
	return map[string]string{}
}

func (m model) canSync() bool {
	return m.session.User != nil && m.session.ServerToken != "" && !m.syncing
}

func (m *model) startSyncIfPossible() tea.Cmd {
	if !m.canSync() {
		return nil
	}
	m.syncing = true
	return m.track(syncCmd(m.cmdCtx(), m.store, m.session.SymKey, m.client, m.devices, m.codec, m.session.ServerToken, m.session.User.ID))
}

func (m model) refreshSyncStatus() tea.Cmd {
	if m.session.User == nil || m.session.ServerToken == "" || m.client == nil {
		return nil
	}
	return m.track(syncStatusCmd(m.cmdCtx(), m.store, m.client, m.devices, m.session.ServerToken, m.session.User.ID))
}

func (m *model) removeConflict(syncID string) {
	for i, c := range m.conflicts {
		if c.SyncID == syncID {
			m.conflicts = append(m.conflicts[:i], m.conflicts[i+1:]...)
			break
		}
	}
	if len(m.conflicts) == 0 {
		m.conflictIdx = 0
		m.screen = screenWelcome
		return
	}
	if m.conflictIdx >= len(m.conflicts) {
		m.conflictIdx = len(m.conflicts) - 1
	}
}

func (m model) selectedEntry() (domain.Entry, bool) {
	if m.entryCursor < 0 || m.entryCursor >= len(m.entries) {
		return domain.Entry{}, false
	}
	return m.entries[m.entryCursor], true
}
