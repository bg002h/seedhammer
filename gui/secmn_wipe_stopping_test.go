package gui

import (
	"testing"
	"testing/synctest"
	"time"

	"seedhammer.com/bspline"
	"seedhammer.com/gui/op"
)

// secmn batch D (sweep1122-sh-wipe-unarmed-while-engraver-stopping), Brian
// 2026-12-06 "D as proposed": no new constant. A stop that never finishes must
// not hold the idle wipe off for ever; the existing clock (idleTimeout, then
// wipeWarningDelay) bounds it.

// TestSecmnWipeArmsWhileEngraverStopping: a job whose goroutine is hung inside
// the spline (a stop that never returns) sits in engraveStopping. The §10.2.4
// warning must still appear idleTimeout after the stop was asked for.
//
// RED on BASE: armed() returns false for engraveStopping, so the idle clock
// never starts and the warning never appears.
func TestSecmnWipeArmsWhileEngraverStopping(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := newDeadlinePlatform()
		p.tickFloor = 2 * time.Second
		p.engraver = newEngraver()

		release := make(chan struct{})
		// Ends the hung goroutine so the bubble can exit, pass or fail.
		defer close(release)
		job := newEngraverJob(p, func(yield func(bspline.Knot) bool) {
			<-release
		}, p.EngraverParams().StepperConfig, suppressStalls)
		g := &wipeGuard{job: job}

		// While the job runs it is unarmed, so Run parks the flow in the
		// screensaver; the stop is requested from the platform's Dirty hook,
		// which runs on Run's own goroutine (the harness's one same-goroutine
		// seam) the first time the saver draws.
		var stopAt, warnAt time.Time
		var armedWhileStopping, stoppingSeen bool
		p.onDirty = func(int) {
			if stopAt.IsZero() && job.Status().State == engraveRunning {
				job.Stop()
				stopAt = time.Now()
				stoppingSeen = job.Status().State == engraveStopping
				armedWhileStopping = g.armed()
				if !armedWhileStopping {
					t.Error("armed() is false while the engraver is stopping: a hung stop holds the idle wipe off for ever")
				}
			}
		}
		var wipedAt time.Time
		sessions := 0
		flow := func(ctx *Context, version string) {
			sessions++
			if sessions > 1 {
				wipedAt = time.Now()
				ctx.Done = true
				return
			}
			ctx.wipe = g
			ctx.Frame(op.Layer())
			job.Start()
			for !ctx.Done {
				ctx.Frame(op.Layer())
			}
		}
		onDraw := func(o op.Op, text string) {
			if warnAt.IsZero() && uiContains(text, "decrypted seed material") {
				warnAt = time.Now()
			}
		}
		mustFinish(t, p, flow, onDraw)

		if !stoppingSeen {
			t.Fatal("INCONCLUSIVE: the job was not in engraveStopping after Stop()")
		}
		if warnAt.IsZero() {
			t.Fatal("the §10.2.4 warning never appeared for a hung stop")
		}
		got := warnAt.Sub(stopAt)
		const tol = 5 * time.Second
		if d, want := wipedAt.Sub(stopAt), idleTimeout+wipeWarningDelay; d < want-tol || d > want+tol {
			t.Errorf("new session started %v after stop, want ~%v", d, want)
		}
		if got < idleTimeout-tol || got > idleTimeout+tol {
			t.Errorf("the warning appeared %v after the stop, want ~%v", got, idleTimeout)
		}
	})
}

// TestSecmnNormalStopFinishesInsideTheWipeBound: a normal stop returns at the
// next knot (quit is checked per knot), so it completes far inside the
// idleTimeout + wipeWarningDelay (3:30) bound that now also covers a hung one.
// The spline here sleeps knotTime per knot to stand in for a slow knot; the
// emulator's engraver itself writes instantly. Each knot is one second, then
// ten, then a worst-case 60 s knot.
func TestSecmnNormalStopFinishesInsideTheWipeBound(t *testing.T) {
	for _, knotTime := range []time.Duration{time.Second, 10 * time.Second, 60 * time.Second} {
		synctest.Test(t, func(t *testing.T) {
			p := newDeadlinePlatform()
			p.tickFloor = 2 * time.Second
			p.engraver = newEngraver()

			// stoppedAt is read where the stop is actually honoured: the
			// engraver stops yielding knots once its quit channel is closed.
			// (Polling job.Status() from the flow would measure the loop's own
			// wakeups, which are quantised by the idle deadline, not the stop.)
			var stopAt, stoppedAt time.Time
			stopped := make(chan struct{})
			job := newEngraverJob(p, func(yield func(bspline.Knot) bool) {
				for i := 0; i < 1000; i++ {
					time.Sleep(knotTime)
					if !yield(bspline.Knot{}) {
						stoppedAt = time.Now()
						close(stopped)
						return
					}
				}
			}, p.EngraverParams().StepperConfig, suppressStalls)

			// Same seam as above: Stop on the first saver draw.
			p.onDirty = func(int) {
				if stopAt.IsZero() && job.Status().State == engraveRunning {
					job.Stop()
					stopAt = time.Now()
				}
			}
			flow := func(ctx *Context, version string) {
				ctx.wipe = &wipeGuard{job: job}
				ctx.Frame(op.Layer())
				job.Start()
				ctx.Frame(op.Layer())
				// Resumed at the stop request (armed again). Keep drawing
				// until the engraver has honoured it.
				for done := false; !ctx.Done && !done; {
					select {
					case <-stopped:
						done = true
					default:
						ctx.Frame(op.Layer())
					}
				}
				ctx.Done = true
			}
			mustFinish(t, p, flow, nil)

			if stoppedAt.IsZero() {
				t.Fatalf("knot %v: the job never reached engraveStopped", knotTime)
			}
			got := stoppedAt.Sub(stopAt)
			t.Logf("knot %v: stop completed %v after the request", knotTime, got)
			if got > knotTime {
				t.Errorf("knot %v: stop took %v, want at most one knot", knotTime, got)
			}
			if bound := idleTimeout + wipeWarningDelay; got >= bound {
				t.Errorf("knot %v: stop took %v, want under %v", knotTime, got, bound)
			}
		})
	}
}
