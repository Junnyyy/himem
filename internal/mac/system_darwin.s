#include "textflag.h"

TEXT host<>(SB),NOSPLIT,$0-0
	JMP libc_mach_host_self(SB)
GLOBL ·machHostSelf(SB), RODATA, $8
DATA ·machHostSelf(SB)/8, $host<>(SB)

TEXT statistics<>(SB),NOSPLIT,$0-0
	JMP libc_host_processor_info(SB)
GLOBL ·hostProcessorInfo(SB), RODATA, $8
DATA ·hostProcessorInfo(SB)/8, $statistics<>(SB)

TEXT memory<>(SB),NOSPLIT,$0-0
	JMP libc_host_statistics64(SB)
GLOBL ·hostStatistics64(SB), RODATA, $8
DATA ·hostStatistics64(SB)/8, $memory<>(SB)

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

TEXT task<>(SB),NOSPLIT,$0-0
	JMP libc_mach_task_self(SB)
GLOBL ·machTaskSelf(SB), RODATA, $8
DATA ·machTaskSelf(SB)/8, $task<>(SB)

TEXT release<>(SB),NOSPLIT,$0-0
	JMP libc_mach_vm_deallocate(SB)
GLOBL ·machVMDeallocate(SB), RODATA, $8
DATA ·machVMDeallocate(SB)/8, $release<>(SB)

TEXT executable<>(SB),NOSPLIT,$0-0
	JMP libc_proc_pidpath(SB)
GLOBL ·procPIDPath(SB), RODATA, $8
DATA ·procPIDPath(SB)/8, $executable<>(SB)

TEXT symbol<>(SB),NOSPLIT,$0-0
	JMP libc_dlsym(SB)
GLOBL ·dlsym(SB), RODATA, $8
DATA ·dlsym(SB)/8, $symbol<>(SB)

TEXT list<>(SB),NOSPLIT,$0-0
	JMP libc_proc_listpids(SB)
GLOBL ·procListPIDs(SB), RODATA, $8
DATA ·procListPIDs(SB)/8, $list<>(SB)
