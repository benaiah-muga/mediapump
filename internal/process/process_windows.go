//go:build windows

package process

import (
	"fmt"
	"os/exec"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

type jobHandle struct {
	job     windows.Handle
	process windows.Handle
}

var (
	activeJobs sync.Map // process ID -> jobHandle
	resumeProc = windows.NewLazySystemDLL("ntdll.dll").NewProc("NtResumeProcess")
)

// Configure starts the child suspended so Attach can place its whole process
// tree in a Job Object before any child can run.
func Configure(cmd *exec.Cmd) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.CreationFlags |= windows.CREATE_SUSPENDED
}

// Attach places a started, suspended process in a kill-on-close Job Object and
// resumes it. Children spawned later inherit the job.
func Attach(cmd *exec.Cmd) error {
	if cmd == nil || cmd.Process == nil {
		return nil
	}
	pid := uint32(cmd.Process.Pid)
	if _, exists := activeJobs.Load(pid); exists {
		return nil
	}
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return fmt.Errorf("create process job: %w", err)
	}
	info := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
	info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, err := windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info))); err != nil {
		_ = windows.CloseHandle(job)
		return fmt.Errorf("configure process job: %w", err)
	}
	process, err := windows.OpenProcess(
		windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE|windows.PROCESS_SUSPEND_RESUME,
		false, pid)
	if err != nil {
		_ = windows.CloseHandle(job)
		return fmt.Errorf("open process for job: %w", err)
	}
	if err := windows.AssignProcessToJobObject(job, process); err != nil {
		_ = windows.CloseHandle(process)
		_ = windows.CloseHandle(job)
		return fmt.Errorf("assign process to job: %w", err)
	}
	if status, _, _ := resumeProc.Call(uintptr(process)); status != 0 {
		_ = windows.TerminateJobObject(job, 1)
		_ = windows.CloseHandle(process)
		_ = windows.CloseHandle(job)
		return fmt.Errorf("resume process: NTSTATUS 0x%x", status)
	}
	activeJobs.Store(pid, jobHandle{job: job, process: process})
	return nil
}

// Terminate stops the processor and any FFmpeg children in its Job Object.
func Terminate(cmd *exec.Cmd, force bool) error {
	if cmd == nil || cmd.Process == nil {
		return nil
	}
	if value, ok := activeJobs.Load(uint32(cmd.Process.Pid)); ok {
		handle := value.(jobHandle)
		return windows.TerminateJobObject(handle.job, 1)
	}
	return cmd.Process.Kill()
}

// Release closes the job handles after the direct child has exited.
func Release(cmd *exec.Cmd) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	if value, ok := activeJobs.LoadAndDelete(uint32(cmd.Process.Pid)); ok {
		handle := value.(jobHandle)
		_ = windows.CloseHandle(handle.process)
		_ = windows.CloseHandle(handle.job)
	}
}
