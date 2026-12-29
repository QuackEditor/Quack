#define _GNU_SOURCE
#include <fcntl.h>
#include <fnmatch.h>
#include <link.h>
#include <stdbool.h>
#include <stdint.h>
#include <string.h>
#include <sys/mman.h>
#include <unistd.h>

// MADV_DONTNEED would also discard private changes, such as a breakpoint.
// Check the whole segment first. Missing pagemap access just skips cleanup.
static bool filePages(int fd, uintptr_t first, size_t count) {
    const uint64_t present = 1ULL << 63, swapped = 1ULL << 62, file = 1ULL << 61;
    uint64_t pages[512];
    while (count) {
        size_t capacity = sizeof(pages) / sizeof(*pages);
        size_t n = count < capacity ? count : capacity;
        size_t bytes = n * sizeof(*pages);
        if (pread(fd, pages, bytes, first * sizeof(*pages)) != (ssize_t)bytes) return false;
        for (size_t i = 0; i < n; i++) {
            if ((pages[i] & swapped) || ((pages[i] & present) && !(pages[i] & file))) return false;
        }
        first += n;
        count -= n;
    }
    return true;
}

// Intel Mesa can pull in LLVM at load time without using it to draw.
// Stay inside the loader callback so the library cannot be unloaded and
// its address reused. Only advise full pages of the executable segment,
// never writable data or relocations made read-only by the loader.
static int trimLLVM(struct dl_phdr_info *lib, size_t size, void *data) {
    (void)size;
    (void)data;
    const char *name = strrchr(lib->dlpi_name, '/');
    name = name ? name + 1 : lib->dlpi_name;
    if (fnmatch("libLLVM.so.[0-9]*", name, 0) && fnmatch("libLLVM-[0-9]*.so*", name, 0)) return 0;

    size_t page = getpagesize();
    for (int i = 0; i < lib->dlpi_phnum; i++) {
        const ElfW(Phdr) *p = &lib->dlpi_phdr[i];
        if (p->p_type != PT_LOAD || p->p_flags != (PF_R | PF_X)) continue;
        uintptr_t start = lib->dlpi_addr + p->p_vaddr;
        size_t count = p->p_filesz / page;
        if (start % page || !count) continue;
        int fd = open("/proc/self/pagemap", O_RDONLY | O_CLOEXEC);
        if (fd < 0) return 1;
        if (filePages(fd, start / page, count))
            madvise((void *)start, count * page, MADV_DONTNEED);
        close(fd);
        return 1;
    }
    return 0;
}

void trimLLVMText(void) {
    dl_iterate_phdr(trimLLVM, NULL);
}
