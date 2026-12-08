// Package envutil 提供进程级环境变量的兜底设置。
package envutil

import (
	"os"
	"os/exec"
	"strings"
	"sync"
)

// 常见 UTF-8 locale，按优先级排列。C.UTF-8 优先：它只保证编码为 UTF-8，
// 消息仍为英文，避免 date/ls 等命令输出本地化中文后干扰脚本解析。
var preferredUTF8Locales = []string{"C.UTF-8", "en_US.UTF-8", "zh_CN.UTF-8"}

var (
	availableOnce sync.Once
	availableList []string
)

// EnsureUTF8Locale 确保进程运行在 UTF-8 locale 下。
//
// fnOS 等系统通过 CGI 启动应用时通常不传递 LANG/LC_*，此时进程落到
// LC_CTYPE=POSIX。C locale 下 bash readline 把多字节字符当单字节处理（中文
// 输入/退格/光标错乱），ls、grep 等工具也会把中文文件名转义成 ???，表现为
// 「控制台中文乱码且命令无法正确执行」。这里在启动时统一兜底：已有 UTF-8
// locale 则保持原样，否则选择一个系统可用的 UTF-8 locale 并设置 LC_ALL。
//
// 只影响本进程及其子进程（工具命令、PTY shell、MCP server 均继承
// os.Environ），不会修改系统配置。
func EnsureUTF8Locale() {
	if hasUTF8Locale() {
		return
	}
	_ = os.Setenv("LC_ALL", PickUTF8Locale())
}

// hasUTF8Locale 报告当前环境是否已指定 UTF-8 locale。
func hasUTF8Locale() bool {
	for _, key := range []string{"LC_ALL", "LC_CTYPE", "LANG"} {
		if isUTF8Locale(os.Getenv(key)) {
			return true
		}
	}
	return false
}

// isUTF8Locale 判断 locale 名称是否表示 UTF-8 编码（兼容 UTF-8 / utf8 写法）。
func isUTF8Locale(name string) bool {
	n := strings.ToLower(strings.TrimSpace(name))
	return strings.Contains(strings.ReplaceAll(n, "-", ""), "utf8")
}

// PickUTF8Locale 返回一个系统已安装的 UTF-8 locale 名称，默认 "C.UTF-8"。
func PickUTF8Locale() string {
	available := availableLocales()
	for _, want := range preferredUTF8Locales {
		for _, have := range available {
			if normalizeLocale(have) == normalizeLocale(want) {
				return want
			}
		}
	}
	return "C.UTF-8"
}

func normalizeLocale(name string) string {
	return strings.ReplaceAll(strings.ToLower(strings.TrimSpace(name)), "-", "")
}

// availableLocales 返回 `locale -a` 的输出（仅缓存一次）；命令不可用时返回空。
func availableLocales() []string {
	availableOnce.Do(func() {
		out, err := exec.Command("locale", "-a").Output()
		if err != nil {
			return
		}
		for _, line := range strings.Split(string(out), "\n") {
			if line = strings.TrimSpace(line); line != "" {
				availableList = append(availableList, line)
			}
		}
	})
	return availableList
}
