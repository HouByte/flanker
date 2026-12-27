package desktop

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/HouByte/flanker/internal/updater"
)

type fakeUpdateController struct {
	snapshot   updater.Snapshot
	prepareErr error
	startErr   error
	startedPID int
	prepare    int
}

func (f *fakeUpdateController) Snapshot() updater.Snapshot { return f.snapshot }

func (f *fakeUpdateController) Prepare(context.Context) error {
	f.prepare++
	return f.prepareErr
}

func (f *fakeUpdateController) StartUpdate(pid int) error {
	f.startedPID = pid
	return f.startErr
}

func TestRestartForUpdateStartsHelperBeforeRequestingNormalQuit(t *testing.T) {
	controller := &fakeUpdateController{}
	app := newApp(nil, nil)
	app.updates = controller
	quit := 0
	app.quit = func() { quit++ }
	if err := app.RestartForUpdate(); err != nil {
		t.Fatal(err)
	}
	if controller.startedPID != os.Getpid() || quit != 1 {
		t.Fatalf("pid = %d, quit calls = %d", controller.startedPID, quit)
	}
}

func TestRestartForUpdateKeepsApplicationOpenWhenHelperDoesNotStart(t *testing.T) {
	controller := &fakeUpdateController{startErr: errors.New("helper failed")}
	app := newApp(nil, nil)
	app.updates = controller
	quit := 0
	app.quit = func() { quit++ }
	if err := app.RestartForUpdate(); err == nil {
		t.Fatal("RestartForUpdate succeeded")
	}
	if quit != 0 {
		t.Fatalf("quit calls = %d", quit)
	}
}

func TestCheckForUpdateUsesControllerAndUnavailableShellIsExplicit(t *testing.T) {
	controller := &fakeUpdateController{prepareErr: updater.ErrBusy}
	app := newApp(nil, nil)
	app.updates = controller
	if err := app.CheckForUpdate(); !errors.Is(err, updater.ErrBusy) || controller.prepare != 1 {
		t.Fatalf("CheckForUpdate error = %v, calls = %d", err, controller.prepare)
	}
	unavailable := newApp(nil, nil).UpdateStatus()
	if unavailable.State != "unavailable" || unavailable.Error == nil {
		t.Fatalf("unavailable snapshot = %+v", unavailable)
	}
	if err := newApp(nil, nil).CheckForUpdate(); !errors.Is(err, updater.ErrUnavailable) {
		t.Fatalf("unmanaged CheckForUpdate error = %v", err)
	}
}
