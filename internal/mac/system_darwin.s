#include "textflag.h"

TEXT host<>(SB),NOSPLIT,$0-0
	JMP libc_mach_host_self(SB)
GLOBL ·machHostSelf(SB), RODATA, $8
DATA ·machHostSelf(SB)/8, $host<>(SB)

TEXT statistics<>(SB),NOSPLIT,$0-0
	JMP libc_host_statistics(SB)
GLOBL ·hostStatistics(SB), RODATA, $8
DATA ·hostStatistics(SB)/8, $statistics<>(SB)

TEXT register<>(SB),NOSPLIT,$0-0
	JMP libc_notify_register_check(SB)
GLOBL ·notifyRegisterCheck(SB), RODATA, $8
DATA ·notifyRegisterCheck(SB)/8, $register<>(SB)

TEXT state<>(SB),NOSPLIT,$0-0
	JMP libc_notify_get_state(SB)
GLOBL ·notifyGetState(SB), RODATA, $8
DATA ·notifyGetState(SB)/8, $state<>(SB)

TEXT usage<>(SB),NOSPLIT,$0-0
	JMP libc_proc_pid_rusage(SB)
GLOBL ·procPIDRusage(SB), RODATA, $8
DATA ·procPIDRusage(SB)/8, $usage<>(SB)

TEXT info<>(SB),NOSPLIT,$0-0
	JMP libc_proc_pidinfo(SB)
GLOBL ·procPIDInfo(SB), RODATA, $8
DATA ·procPIDInfo(SB)/8, $info<>(SB)

TEXT timebase<>(SB),NOSPLIT,$0-0
	JMP libc_mach_timebase_info(SB)
GLOBL ·machTimebaseInfo(SB), RODATA, $8
DATA ·machTimebaseInfo(SB)/8, $timebase<>(SB)

TEXT absolute<>(SB),NOSPLIT,$0-0
	JMP libc_mach_absolute_time(SB)
GLOBL ·machAbsoluteTime(SB), RODATA, $8
DATA ·machAbsoluteTime(SB)/8, $absolute<>(SB)
