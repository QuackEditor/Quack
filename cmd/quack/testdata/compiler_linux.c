// Exercise the loader callback without relying on the host's GL driver
// or access to pagemap. Page 513 starts a second read.
#define _GNU_SOURCE
#include <assert.h>
#include <fcntl.h>
#include <stdint.h>
#include <string.h>
#include <sys/mman.h>
#include <unistd.h>

static uint64_t entries[514];
static int advised;
static ssize_t readPages(int fd, void *buf, size_t bytes, off_t offset) {
    assert(fd == 7);
    if (offset + bytes > sizeof(entries)) return 0;
    memcpy(buf, (char *)entries + offset, bytes);
    return bytes;
}
static int advise(void *start, size_t bytes, int how) {
    size_t page = getpagesize();
    assert((uintptr_t)start == page);
    assert(bytes == 513 * page && how == MADV_DONTNEED);
    advised++;
    return 0;
}
#define open(path, flags) 7
#define close(fd) ((void)0)
#define pread readPages
#define madvise advise
#include "../compiler_linux.c"

int main(void) {
    size_t page = getpagesize();
    ElfW(Phdr) segment = {.p_type = PT_LOAD, .p_filesz = 514 * page - 1, .p_flags = PF_R | PF_X};
    struct dl_phdr_info lib = {.dlpi_name = "/lib/libother.so.1", .dlpi_addr = page,
                              .dlpi_phdr = &segment, .dlpi_phnum = 1};
    entries[1] = (1ULL << 63) | (1ULL << 61); // resident file page
    trimLLVM(&lib, sizeof(lib), NULL);
    lib.dlpi_name = "/lib/libLLVM.so.20.1";
    segment.p_flags |= PF_W;
    trimLLVM(&lib, sizeof(lib), NULL);
    segment.p_flags = PF_R | PF_X;
    entries[513] = 1ULL << 63; // private copy
    trimLLVM(&lib, sizeof(lib), NULL);
    entries[513] = 1ULL << 62; // swapped out
    trimLLVM(&lib, sizeof(lib), NULL);
    entries[513] = 0;
    segment.p_filesz++; // one more full page, short pagemap read
    trimLLVM(&lib, sizeof(lib), NULL);
    assert(advised == 0);

    segment.p_filesz--;
    trimLLVM(&lib, sizeof(lib), NULL);
    assert(advised == 1);
    lib.dlpi_name = "libLLVM-17.so.1";
    trimLLVM(&lib, sizeof(lib), NULL);
    assert(advised == 2);
}
