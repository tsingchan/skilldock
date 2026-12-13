//go:build !windows

package watch

import "errors"

const protectedArchives = false

func protectArchive([]byte, bool) ([]byte, error) {
	return nil, errors.New("请在原 Windows 账号下打开这份加密备份。")
}
