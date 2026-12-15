// drop_prctl_contract_test.go: the drop sequence's prctl calls must go
// through unix.SYS_PRCTL. unix.Syscall's first argument is the SYSCALL
// NUMBER — unix.PR_SET_KEEPCAPS (8) and unix.PR_CAPBSET_DROP (24) are
// the lseek / sched_setscheduler syscall numbers on amd64, so the old
// calls performed THOSE syscalls (live witness: "PR_SET_KEEPCAPS:
// illegal seek" — ESPIPE — at every boot; the frr service never
// enabled, zebra's pidfile never appeared). This test pins the source
// shape: every prctl option constant must appear as unix.SYS_PRCTL's
// argument, never as unix.Syscall's first argument.
package main

import (
	"os"
	"regexp"
	"testing"
)

func TestDropSequencePrctlUsesSyscallNumber(t *testing.T) {
	src, err := os.ReadFile("main.go")
	if err != nil {
		t.Fatal(err)
	}
	bad := regexp.MustCompile(`unix\.Syscall\(\s*unix\.PR_`)
	if bad.Match(src) {
		t.Fatal("unix.Syscall(<unix.PR_*>, ...) invokes the WRONG syscall: the first argument must be unix.SYS_PRCTL with the option in arg1")
	}
	good := regexp.MustCompile(`unix\.Syscall\(\s*unix\.SYS_PRCTL,\s*unix\.PR_`)
	if !good.Match(src) {
		t.Fatal("the drop sequence must call prctl via unix.SYS_PRCTL")
	}
}
