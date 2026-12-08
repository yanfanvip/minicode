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
	if pick := PickUTF8Locale(); pick != "" {
		_ = os.Setenv("LC_ALL", pick)
	}
}

// hasUTF8Locale 报告当前环境实际生效的 locale 是否为 UTF-8。
//
// 必须按 POSIX 的覆盖顺序判断：LC_ALL > LC_CTYPE > LANG。只要前一级非空，
// 后一级就不生效——例如 LC_ALL=C 配 LANG=en_US.UTF-8 时 shell 仍运行在 C
// locale，逐个变量「任一命中即返回 true」会漏掉这种需要兜底的情况。
func hasUTF8Locale() bool {
	for _, key := range []string{"LC_ALL", "LC_CTYPE", "LANG"} {
		value := strings.TrimSpace(os.Getenv(key))
		if value == "" {
			continue // 未设置，看下一级优先级
		}
		return isUTF8Locale(value) // 第一个非空级别决定实际 locale
	}
	return false
}

// isUTF8Locale 判断 locale 名称是否表示 UTF-8 编码（兼容 UTF-8 / utf8 写法）。
func isUTF8Locale(name string) bool {
	n := strings.ToLower(strings.TrimSpace(name))
	return strings.Contains(strings.ReplaceAll(n, "-", ""), "utf8")
}

// PickUTF8Locale 返回一个系统已安装的 UTF-8 locale 名称。
//
// 返回空串表示无法确定可用的 UTF-8 locale：此时调用方不应设置 LC_ALL，
// 否则 locale 不存在的值会让每个子进程打印 "cannot change locale" 警告。
// `locale -a` 不可用（命令缺失/执行失败）时退回 "C.UTF-8"——现代 glibc
// 内置该 locale，这是最可能生效的默认值。
func PickUTF8Locale() string {
	available := availableLocales()
	if len(available) == 0 {
		return "C.UTF-8"
	}
	return pickUTF8LocaleFrom(available)
}

// pickUTF8LocaleFrom 从已安装的 locale 列表里按优先级挑选；没有匹配返回空。
func pickUTF8LocaleFrom(available []string) string {
	for _, want := range preferredUTF8Locales {
		for _, have := range available {
			if normalizeLocale(have) == normalizeLocale(want) {
				return want
			}
		}
	}
	return ""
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
