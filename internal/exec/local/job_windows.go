package local

import (
	"fmt"
	"math"
	"syscall"
	"unsafe"
)

var (
	kernel32            = syscall.NewLazyDLL("kernel32.dll")
	ntdll               = syscall.NewLazyDLL("ntdll.dll")
	procCreateJob       = kernel32.NewProc("CreateJobObjectW")
	procSetJobInfo      = kernel32.NewProc("SetInformationJobObject")
	procAssignJob       = kernel32.NewProc("AssignProcessToJobObject")
	procTerminateJob    = kernel32.NewProc("TerminateJobObject")
	procNtResumeProcess = ntdll.NewProc("NtResumeProcess")
)

const (
	createSuspended       = 0x00000004
	killOnJobClose        = 0x00002000
	jobExtendedLimit      = 9
	processSetQuota       = 0x0100
	processSuspendResume  = 0x0800
	terminatedByVtcStatus = 1
)

type ioCounters struct {
	readOps, writeOps, otherOps, readBytes, writeBytes, otherBytes uint64
}

type basicLimit struct {
	perProcessUserTime, perJobUserTime int64
	flags                              uint32
	minWorkingSet, maxWorkingSet       uintptr
	activeProcesses                    uint32
	affinity                           uintptr
	priorityClass, schedulingClass     uint32
}

type extendedLimit struct {
	basic                            basicLimit
	io                               ioCounters
	processMemory, jobMemory         uintptr
	peakProcessMemory, peakJobMemory uintptr
}

type job struct {
	handle syscall.Handle
}

func newJob() (*job, error) {
	h, _, err := procCreateJob.Call(0, 0)
	if h == 0 {
		return nil, fmt.Errorf("CreateJobObject: %w", err)
	}
	j := &job{handle: syscall.Handle(h)}
	info := extendedLimit{basic: basicLimit{flags: killOnJobClose}}
	if ok, _, err := procSetJobInfo.Call(h, jobExtendedLimit, uintptr(unsafe.Pointer(&info)), unsafe.Sizeof(info)); ok == 0 {
		j.close()
		return nil, fmt.Errorf("SetInformationJobObject: %w", err)
	}
	return j, nil
}

func (j *job) adopt(pid int) error {
	if pid <= 0 || pid > math.MaxUint32 {
		return fmt.Errorf("process id %d", pid)
	}
	p, err := syscall.OpenProcess(processSetQuota|syscall.PROCESS_TERMINATE|processSuspendResume, false, uint32(pid))
	if err != nil {
		return fmt.Errorf("OpenProcess: %w", err)
	}
	defer func() { _ = syscall.CloseHandle(p) }()
	if ok, _, err := procAssignJob.Call(uintptr(j.handle), uintptr(p)); ok == 0 {
		return fmt.Errorf("AssignProcessToJobObject: %w", err)
	}
	if status, _, _ := procNtResumeProcess.Call(uintptr(p)); status != 0 {
		return fmt.Errorf("NtResumeProcess: status %#x", status)
	}
	return nil
}

func (j *job) terminate() error {
	if ok, _, err := procTerminateJob.Call(uintptr(j.handle), terminatedByVtcStatus); ok == 0 {
		return fmt.Errorf("TerminateJobObject: %w", err)
	}
	return nil
}

func (j *job) close() {
	_ = syscall.CloseHandle(j.handle)
}
