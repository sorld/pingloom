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

// Индекс интерфейса и IPv4 следующего узла в MIB_IPFORWARDROW.
// Для адреса на локальном сегменте next hop может быть нулевым.
func bestPath(dst string) adapter {
	if !validIP(dst) {
		return adapter{}
	}
	var row [14]uint32
	if code, _, _ := bestRoute.Call(ipNumber(dst), 0, uintptr(unsafe.Pointer(&row[0]))); code != 0 {
		return adapter{}
	}
	route := adapter{Index: int(row[4])}
	if row[3] != 0 {
		var b [4]byte
		binary.LittleEndian.PutUint32(b[:], row[3])
		route.Gateway = netip.AddrFrom4(b).String()
	}
	return route
}

func readPaths(game string) (link, [4]adapter) {
	paths := [4]adapter{{}, bestPath(controlA), bestPath(controlB), bestPath(game)}
	paths[0] = paths[1]
	n := link{Active: paths[1], Others: []adapter{}}
	var size uint32
	syscall.GetAdaptersInfo(nil, &size)
	if size == 0 || size > 16*1024*1024 {
		return n, paths
	}
	buf := make([]byte, size)
	first := (*syscall.IpAdapterInfo)(unsafe.Pointer(&buf[0]))
	if syscall.GetAdaptersInfo(first, &size) != nil {
		return n, paths
	}
	for a := first; a != nil; a = a.Next {
		inf, err := net.InterfaceByIndex(int(a.Index))
		if err != nil || inf.Flags&net.FlagUp == 0 || inf.Flags&net.FlagLoopback != 0 {
			continue
		}
		device := adapter{Index: int(a.Index), Name: inf.Name, IP: cstr(a.IpAddressList.IpAddress.String), Gateway: cstr(a.GatewayList.IpAddress.String),
			Tunnel: looksLikeTunnel(a.Type, inf.Name, strings.TrimRight(string(a.Description[:]), "\x00"))}
		if !validIP(device.Gateway) {
			device.Gateway = ""
		}
		for i, path := range paths {
			if path.Index != device.Index {
				continue
			}
			paths[i] = device
			if validIP(path.Gateway) {
				paths[i].Gateway = path.Gateway
			}
		}
		if device.Index == paths[1].Index {
			n.Active = paths[1]
		} else if validIP(device.IP) && device.Gateway != "" {
			n.Others = append(n.Others, device)
		}
	}
	runtime.KeepAlive(buf)
	return n, paths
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
