package ui

import (
	"time"

	"charm.land/bubbles/v2/progress"
	"charm.land/huh/v2"

	"github.com/mersikovs/GophKeeper/internal/gophkeeper/app"
	"github.com/mersikovs/GophKeeper/internal/gophkeeper/domain"
)

type screen int

const (
	screenMenu screen = iota
	screenLogin
	screenRegister
	screenWelcome
	screenEntries
	screenActivity
	screenDevices
	screenEntryNew
	screenEntryMeta
	screenTransferRequest
	screenTransferExport
	screenTransferImport
	screenConflict
)

type model struct {
	screen           screen
	form             *huh.Form
	version          string
	width            int
	height           int
	err              error
	quitConfirming   bool
	quitting         bool
	deleteConfirming bool
	deleteEntryID    int64
	deleteEntryTitle string
	deleteEntryKind  string
	cursor           int
	connected        bool
	connErr          error
	store            Store
	devices          Devices
	codec            app.Codec
	ops              *ops

	loggedIn bool
	session  app.Session
	loginErr error

	entries       []domain.Entry
	entriesErr    error
	entryCursor   int
	entriesOffset int

	activities       []domain.Activity
	activitiesErr    error
	activitiesOffset int

	deviceList       []domain.Device
	deviceCurrentID  string
	deviceErr        error
	deviceCursor     int
	devicesLoaded    bool
	deviceConfirming bool
	revokeDeviceID   string

	revealedValue string
	revealedID    int64

	noticeSeconds int
	noticeKind    string

	pendingKind         string
	pendingTitle        string
	pendingPayload      *domain.EntryPayload
	pendingMetaCount    int
	fileDriveIdx        int
	transferFingerprint string
	noticeText          string
	clipboardExpected   string

	editingEntryID int64

	progress     progress.Model
	copying      bool
	copyTotal    int64
	copyDone     int64
	sendProgress func(float64)
	client       Remote

	lastActivity     time.Time
	lockGen          uint64
	syncing          bool
	conflicts        []app.Conflict
	conflictIdx      int
	syncKnown        bool
	syncPercent      int
	syncLocalActive  int64
	syncLocalClean   int64
	syncServerActive int64
	syncPendingPush  int64
	syncPendingPull  int64
}
