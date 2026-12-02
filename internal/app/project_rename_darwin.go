package app

import "golang.org/x/sys/unix"

func publishProjectCheckout(from, to string) error {
	return unix.RenamexNp(from, to, unix.RENAME_EXCL)
}
