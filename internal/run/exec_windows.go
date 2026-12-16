package run

import (
	"fmt"
	"os"
	"os/exec"
	"unsafe"

	"golang.org/x/sys/windows"
)

// passThrough starts the program and waits for it.
func passThrough(argv []string) (int, error) {
	job, err := killedWithUs()
	if err != nil {
		return 0, fmt.Errorf("job object: %w", err)
	}
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	noConsole(cmd)
	if err := cmd.Start(); err != nil {
		return 0, err
	}
	err = cmd.Wait()
	// The program ended by itself. What it left running on purpose stays.
	if lerr := limit(job, 0); lerr != nil {
		fmt.Fprintln(os.Stderr, "clutch-native exec: job object:", lerr)
	}
	if cmd.ProcessState == nil {
		return 0, err
	}
	return exitStatus(cmd.ProcessState), nil
}

// killedWithUs puts this process in a job that ends with it. Whoever kills
// the helper can't reach the program it started, so the system does it: the
// job's only handle closes with the helper. Being in the job before the
// program starts leaves no moment in which a child could escape it.
func killedWithUs() (windows.Handle, error) {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return 0, err
	}
	if err := limit(job, windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE); err != nil {
		return 0, err
	}
	return job, windows.AssignProcessToJobObject(job, windows.CurrentProcess())
}

func limit(job windows.Handle, flags uint32) error {
	var info windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	info.BasicLimitInformation.LimitFlags = flags
	_, err := windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info)))
	return err
}
