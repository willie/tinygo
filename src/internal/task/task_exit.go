//go:build scheduler.tasks || scheduler.asyncify || scheduler.cores

package task

import "sync/atomic"

var (
	mainTask           *Task
	liveTasks          uint32
	mainExitedByGoexit uint32
)

func addLiveTask(t *Task) {
	if mainTask == nil {
		mainTask = t
	}
	atomic.AddUint32(&liveTasks, 1)
}

func NumGoroutine() int {
	return int(atomic.LoadUint32(&liveTasks))
}

// Goexit exits the current task because runtime.Goexit was called.
func Goexit() {
	exit(true)
}

// Exit exits the current task after its entry function returns.
func Exit() {
	exit(false)
}

// ResumeOnExit makes the current task schedule next once it has exited.
// The task still returns from its function, so with -gc=rc its frames
// release what they hold.
func ResumeOnExit(next *Task) {
	Current().resumeOnExit = next
}

func exit(goexit bool) {
	finishTask(goexit)
	exitPause()
	runtimeFatal("unreachable")
}

// finishTask does the bookkeeping for a task that exits. It returns, so with
// -gc=rc it releases the references it held.
func finishTask(goexit bool) {
	t := Current()
	if goexit {
		t.state.releaseArgs()
	}
	next := t.resumeOnExit
	t.resumeOnExit = nil
	if hasReleasableStack {
		t.Exited = true
	}
	if next != nil {
		synctestTaskWake(next)
	}
	exitSynctest(t)
	remaining := atomic.AddUint32(&liveTasks, ^uint32(0))
	if t == mainTask {
		if goexit {
			if remaining == 0 {
				runtimeFatal("all goroutines are asleep - deadlock!")
			}
			atomic.StoreUint32(&mainExitedByGoexit, 1)
		}
	} else if atomic.LoadUint32(&mainExitedByGoexit) != 0 && remaining == 0 {
		runtimeFatal("all goroutines are asleep - deadlock!")
	}
	if next != nil {
		scheduleTaskNoWake(next)
	}
}
