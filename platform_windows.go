package main

import (
	"encoding/binary"
	"fmt"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"syscall"
	"unsafe"
)

const windowsHost = true

var systemDir = filepath.Join(os.Getenv("SystemRoot"), "System32")
var ipHelper = syscall.NewLazyDLL(filepath.Join(systemDir, "iphlpapi.dll"))
var openICMP = ipHelper.NewProc("IcmpCreateFile")
var sendICMP = ipHelper.NewProc("IcmpSendEcho2Ex")
var closeICMP = ipHelper.NewProc("IcmpCloseHandle")
var bestRoute = ipHelper.NewProc("GetBestRoute")
var shellExecute = syscall.NewLazyDLL(filepath.Join(systemDir, "shell32.dll")).NewProc("ShellExecuteW")
var messageBox = syscall.NewLazyDLL(filepath.Join(systemDir, "user32.dll")).NewProc("MessageBoxW")

func ipNumber(ip string) uintptr {
	v := net.ParseIP(ip).To4()
	if v == nil {
		return 0
	}
	return uintptr(binary.LittleEndian.Uint32(v))
}

// Синхронный ICMP API Windows работает в обычном пользовательском процессе.
// Ошибка локального API не попадает в статистику потерянных пакетов.
func probe(source, ip string) int {
	dest := ipNumber(ip)
	if dest == 0 || (source != "" && ipNumber(source) == 0) {
		return missing
	}
	h, _, _ := openICMP.Call()
	if h == 0 || h == ^uintptr(0) {
		return missing
	}
	defer closeICMP.Call(h)
	var reply [512]byte
	payload := [8]byte{'p', 'i', 'n', 'g', 'l', 'o', 'o', 'm'}
	count, _, err := sendICMP.Call(h, 0, 0, 0, ipNumber(source), dest,
		uintptr(unsafe.Pointer(&payload[0])), uintptr(len(payload)), 0,
		uintptr(unsafe.Pointer(&reply[0])), uintptr(len(reply)), 800)
	if count == 0 {
		if err == syscall.Errno(11010) || err == syscall.Errno(1460) {
			return timeout
		}
		return missing
	}
	status := binary.LittleEndian.Uint32(reply[4:8])
	if status == 11010 {
		return timeout
	}
	if status != 0 {
		return missing
	}
	return int(binary.LittleEndian.Uint32(reply[8:12]))
}

func cstr(p [16]byte) string { return strings.TrimRight(string(p[:]), "\x00") }

func readNetwork() link {
	var tab [14]uint32
	code, _, _ := bestRoute.Call(ipNumber(controlA), 0, uintptr(unsafe.Pointer(&tab[0])))
	result := link{Others: []adapter{}}
	if code == 0 {
		result.Active.Index = int(tab[4])
		if tab[3] != 0 {
			var b [4]byte
			binary.LittleEndian.PutUint32(b[:], tab[3])
			result.Active.Gateway = netip.AddrFrom4(b).String()
		}
	}
	var size uint32
	syscall.GetAdaptersInfo(nil, &size)
	if size == 0 || size > 16*1024*1024 {
		return result
	}
	buf := make([]byte, size)
	first := (*syscall.IpAdapterInfo)(unsafe.Pointer(&buf[0]))
	if syscall.GetAdaptersInfo(first, &size) != nil {
		return result
	}
	for a := first; a != nil; a = a.Next {
		inf, err := net.InterfaceByIndex(int(a.Index))
		if err != nil || inf.Flags&net.FlagUp == 0 || inf.Flags&net.FlagLoopback != 0 {
			continue
		}
		item := adapter{int(a.Index), inf.Name, cstr(a.IpAddressList.IpAddress.String), cstr(a.GatewayList.IpAddress.String)}
		if item.Index == result.Active.Index {
			if result.Active.Gateway != "" {
				item.Gateway = result.Active.Gateway
			}
			if !validIP(item.Gateway) {
				item.Gateway = ""
			}
			result.Active = item
		} else if validIP(item.IP) && validIP(item.Gateway) {
			result.Others = append(result.Others, item)
		}
	}
	runtime.KeepAlive(buf)
	return result
}

func executables() []string {
	snap, err := syscall.CreateToolhelp32Snapshot(syscall.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return []string{}
	}
	defer syscall.CloseHandle(snap)
	var rec syscall.ProcessEntry32
	rec.Size = uint32(unsafe.Sizeof(rec))
	files := map[string]bool{}
	for err = syscall.Process32First(snap, &rec); err == nil; err = syscall.Process32Next(snap, &rec) {
		name := syscall.UTF16ToString(rec.ExeFile[:])
		if validExe(name) {
			files[name] = true
		}
	}
	result := []string{}
	for name := range files {
		result = append(result, name)
	}
	sort.Strings(result)
	return result
}

// Окно Edge открывается в режиме приложения. При отсутствии Edge используем браузер по умолчанию.
func openPanel(url string) error {
	for _, base := range []string{os.Getenv("ProgramFiles(x86)"), os.Getenv("ProgramFiles")} {
		if base == "" {
			continue
		}
		path := filepath.Join(base, "Microsoft", "Edge", "Application", "msedge.exe")
		if _, err := os.Stat(path); err == nil {
			cmd := exec.Command(path, "--app="+url, "--window-size=1160,810")
			if cmd.Start() == nil {
				go cmd.Wait()
				return nil
			}
		}
	}
	return execute("open", url, "", 1)
}
func execute(verb, file, params string, show uintptr) error {
	v, _ := syscall.UTF16PtrFromString(verb)
	f, _ := syscall.UTF16PtrFromString(file)
	p, _ := syscall.UTF16PtrFromString(params)
	ok, _, _ := shellExecute.Call(0, uintptr(unsafe.Pointer(v)), uintptr(unsafe.Pointer(f)), uintptr(unsafe.Pointer(p)), 0, show)
	if ok <= 32 {
		return fmt.Errorf("Запуск отменен или недоступен (код %d)", ok)
	}
	return nil
}
func elevate(port, key string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	return execute("runas", exe, "-helper "+port+" "+key, 0)
}

func showError(s string) {
	a, _ := syscall.UTF16PtrFromString(s)
	b, _ := syscall.UTF16PtrFromString("Pingloom")
	messageBox.Call(0, uintptr(unsafe.Pointer(a)), uintptr(unsafe.Pointer(b)), 0x10)
}
func shell(source string, env []string) error {
	cmd := exec.Command(filepath.Join(systemDir, "WindowsPowerShell", "v1.0", "powershell.exe"), "-NoLogo", "-NonInteractive", "-NoProfile", "-Command", source)
	cmd.Dir = systemDir
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	cmd.Env = append(os.Environ(), env...)
	b, err := cmd.CombinedOutput()
	if err != nil {
		text := strings.TrimSpace(string(b))
		if len(text) > 520 {
			text = text[:520]
		}
		if text == "" {
			text = err.Error()
		}
		return fmt.Errorf("Windows QoS / TCPIP. %s", text)
	}
	return nil
}
