package filelock

import (
	"bufio"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// holdEnv names the lock file a helper process is asked to hold.
const holdEnv = "ALAMINO_FILELOCK_TEST_HOLD"

// TestMain lets the test binary stand in for another program: started with
// holdEnv set, it takes the lock, says so, and holds it until it is killed.
func TestMain(m *testing.M) {
	if path := os.Getenv(holdEnv); path != "" {
		if _, taken, err := TryLock(path); err != nil || !taken {
			os.Stdout.WriteString("not taken\n")
			os.Exit(1)
		}
		os.Stdout.WriteString("held\n")
		time.Sleep(time.Hour)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func TestALockIsHeldByOneAtATime(t *testing.T) {
	path := filepath.Join(t.TempDir(), "check.lock")
	first, taken, err := TryLock(path)
	if err != nil || !taken {
		t.Fatalf("the first lock: %v, %v", taken, err)
	}
	if second, taken, err := TryLock(path); err != nil || taken || second != nil {
		t.Errorf("a second lock while the first is held: %v, %v, want it not taken", taken, err)
	}
	if err := first.Unlock(); err != nil {
		t.Fatalf("Unlock: %v", err)
	}
	// Giving it back twice is harmless.
	if err := first.Unlock(); err != nil {
		t.Errorf("a second Unlock: %v", err)
	}
	third, taken, err := TryLock(path)
	if err != nil || !taken {
		t.Fatalf("a lock after the first was given back: %v, %v", taken, err)
	}
	third.Unlock()
}

func TestALockThatCannotBeMadeIsAnError(t *testing.T) {
	if _, taken, err := TryLock(filepath.Join(t.TempDir(), "no-such-folder", "check.lock")); err == nil || taken {
		t.Errorf("a lock in a folder that is not there: %v, %v, want an error", taken, err)
	}
}

// The lock is the system's, so it ends with the program that holds it, even
// one that was killed before it could give the lock back.
func TestALockEndsWithTheProgramThatHeldIt(t *testing.T) {
	path := filepath.Join(t.TempDir(), "check.lock")
	holder := exec.Command(os.Args[0])
	holder.Env = append(os.Environ(), holdEnv+"="+path)
	out, err := holder.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := holder.Start(); err != nil {
		t.Fatal(err)
	}
	killed := false
	defer func() {
		if !killed {
			holder.Process.Kill()
			holder.Wait()
		}
	}()
	if line, err := bufio.NewReader(out).ReadString('\n'); err != nil || line != "held\n" {
		t.Fatalf("the other program said %q (err %v), want it to hold the lock", line, err)
	}

	if _, taken, err := TryLock(path); err != nil || taken {
		t.Fatalf("a lock another program holds: %v, %v, want it not taken", taken, err)
	}

	if err := holder.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	holder.Wait()
	killed = true
	lock, taken, err := TryLock(path)
	if err != nil || !taken {
		t.Fatalf("a lock whose holder was killed: %v, %v, want it taken", taken, err)
	}
	lock.Unlock()
}
