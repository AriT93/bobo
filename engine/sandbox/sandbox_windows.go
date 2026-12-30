package sandbox

import (
	"errors"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// None of this has run yet. It compiles.

type extra struct {
	job   windows.Handle
	token windows.Token
}

func (e *extra) release() {
	if e.job != 0 {
		windows.CloseHandle(e.job)
	}
	if e.token != 0 {
		e.token.Close()
	}
}

var (
	procCreateRestrictedToken = windows.NewLazySystemDLL("advapi32.dll").NewProc("CreateRestrictedToken")
	procGetProcessMemoryInfo  = windows.NewLazySystemDLL("kernel32.dll").NewProc("K32GetProcessMemoryInfo")
)

// offMain matters on Linux only.
func offMain(f func()) { f() }

// start runs the program with a token without privileges at low integrity, so
// that it cannot change the user's files, and in a job that bounds its memory,
// forbids child processes and ends with the parent. It can still read files and
// use the network. An AppContainer would be needed to stop that. So this is not
// enough for Status.Active, and pages need Config.Off, which changes nothing
// here.
//
// The program joins the job right after it has started. Until then it runs only
// our own code, since it waits for its first message.
func (p *Process) start(c Config) (err error) {
	defer func() {
		if err != nil {
			p.release()
		}
	}()
	if p.job, err = newJob(c.Memory); err != nil {
		return err
	}
	p.cmd = command(c, c.Path, c.Args...)
	if p.token, err = lowToken(); err != nil {
		return err
	}
	p.cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW, Token: syscall.Token(p.token)}
	if err := p.cmd.Start(); err != nil {
		return err
	}
	h, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(p.Pid()))
	if err == nil {
		err = windows.AssignProcessToJobObject(p.job, h)
		windows.CloseHandle(h)
	}
	if err != nil {
		p.cmd.Process.Kill()
		p.cmd.Wait()
	}
	return err
}

func newJob(memory int64) (windows.Handle, error) {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return 0, err
	}
	var l windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	l.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE |
		windows.JOB_OBJECT_LIMIT_ACTIVE_PROCESS | windows.JOB_OBJECT_LIMIT_DIE_ON_UNHANDLED_EXCEPTION
	l.BasicLimitInformation.ActiveProcessLimit = 1
	if memory > 0 {
		l.BasicLimitInformation.LimitFlags |= windows.JOB_OBJECT_LIMIT_PROCESS_MEMORY
		l.ProcessMemoryLimit = uintptr(memory)
	}
	ui := windows.JOBOBJECT_BASIC_UI_RESTRICTIONS{UIRestrictionsClass: windows.JOB_OBJECT_UILIMIT_DESKTOP |
		windows.JOB_OBJECT_UILIMIT_DISPLAYSETTINGS | windows.JOB_OBJECT_UILIMIT_EXITWINDOWS |
		windows.JOB_OBJECT_UILIMIT_GLOBALATOMS | windows.JOB_OBJECT_UILIMIT_HANDLES |
		windows.JOB_OBJECT_UILIMIT_READCLIPBOARD | windows.JOB_OBJECT_UILIMIT_WRITECLIPBOARD |
		windows.JOB_OBJECT_UILIMIT_SYSTEMPARAMETERS}
	_, err = windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&l)), uint32(unsafe.Sizeof(l)))
	if err == nil {
		_, err = windows.SetInformationJobObject(job, windows.JobObjectBasicUIRestrictions, uintptr(unsafe.Pointer(&ui)), uint32(unsafe.Sizeof(ui)))
	}
	if err != nil {
		windows.CloseHandle(job)
		return 0, err
	}
	return job, nil
}

// lowToken copies our token without privileges and at low integrity.
func lowToken() (windows.Token, error) {
	var own windows.Token
	const access = windows.TOKEN_DUPLICATE | windows.TOKEN_ASSIGN_PRIMARY | windows.TOKEN_QUERY | windows.TOKEN_ADJUST_DEFAULT
	if err := windows.OpenProcessToken(windows.CurrentProcess(), access, &own); err != nil {
		return 0, err
	}
	defer own.Close()
	const disableMaxPrivilege = 1
	var t windows.Token
	r, _, err := procCreateRestrictedToken.Call(uintptr(own), disableMaxPrivilege, 0, 0, 0, 0, 0, 0, uintptr(unsafe.Pointer(&t)))
	if r == 0 {
		return 0, err
	}
	sid, err := windows.CreateWellKnownSid(windows.WinLowLabelSid)
	if err == nil {
		label := windows.Tokenmandatorylabel{Label: windows.SIDAndAttributes{Sid: sid, Attributes: windows.SE_GROUP_INTEGRITY}}
		err = windows.SetTokenInformation(t, windows.TokenIntegrityLevel, (*byte)(unsafe.Pointer(&label)), label.Size())
	}
	if err != nil {
		t.Close()
		return 0, err
	}
	return t, nil
}

func enter(*Status) {}

func leaks() []string { return []string{"reading files", "using the network"} }

func closeInherited() {} // Go passes the three standard handles only

func limitResources(s *Status, _ int64) {
	s.add("job object", nil)
	s.add("low integrity token", nil)
	s.add("AppContainer", errors.New("not implemented"))
}

// memory is the committed memory of the process.
func memory(p *Process) (int64, error) {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(p.Pid()))
	if err != nil {
		return 0, err
	}
	defer windows.CloseHandle(h)
	var c struct {
		size, faults                                               uint32
		peakWorkingSet, workingSet, peakPaged, paged, peakNonPaged uintptr
		nonPaged, pagefile, peakPagefile, private                  uintptr
	}
	c.size = uint32(unsafe.Sizeof(c))
	if r, _, err := procGetProcessMemoryInfo.Call(uintptr(h), uintptr(unsafe.Pointer(&c)), uintptr(c.size)); r == 0 {
		return 0, err
	}
	return int64(c.private), nil
}
