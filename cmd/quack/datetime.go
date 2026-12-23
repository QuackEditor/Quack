package main

/*
#include <stdint.h>
#include <stddef.h>
#include <time.h>

#if defined(__APPLE__)
int formatLocalDateTime(int64_t seconds, char *out, size_t size);
#elif defined(_WIN32)
#include <windows.h>
static int formatLocalDateTime(int64_t seconds, char *out, size_t size) {
    __time64_t stamp = seconds;
    struct tm t;
    if (_localtime64_s(&t, &stamp)) return 0;
    SYSTEMTIME st = {t.tm_year + 1900, t.tm_mon + 1, t.tm_wday, t.tm_mday,
                     t.tm_hour, t.tm_min, t.tm_sec, 0};
    WCHAR buf[256];
    int n = GetDateFormatW(LOCALE_USER_DEFAULT, DATE_SHORTDATE, &st, NULL, buf, 256);
    if (!n || n >= 256) return 0;
    buf[n-1] = L' ';
    if (!GetTimeFormatW(LOCALE_USER_DEFAULT, 0, &st, NULL, buf+n, 256-n)) return 0;
    return WideCharToMultiByte(CP_UTF8, 0, buf, -1, out, (int)size, NULL, NULL);
}
#else
#include <locale.h>
#ifdef __FreeBSD__
#include <xlocale.h>
#endif
#include <langinfo.h>
#include <string.h>

static int formatLocalDateTime(int64_t seconds, char *out, size_t size) {
    time_t stamp = seconds;
    struct tm t;
    if (stamp != seconds || !localtime_r(&stamp, &t)) return 0;
    // Keep the process locale untouched while formatting on the UI thread.
    locale_t loc = newlocale(LC_TIME_MASK, "", (locale_t)0);
    if (!loc) return 0;
    const char *order = nl_langinfo_l(D_FMT, loc);
    const char *fmt = "%x %X";
    if (!strncmp(order, "%d", 2) || !strncmp(order, "%e", 2)) fmt = "%e %b %Y %X";
    if (!strncmp(order, "%m", 2)) fmt = "%b %e, %Y %X";
    int n = strftime_l(out, size, fmt, &t, loc);
    freelocale(loc);
    return n;
}
#endif
*/
import "C"

import (
	"strings"
	"time"
	"unicode/utf8"
)

func localDateTime(seconds int64) string {
	var buf [256]C.char
	if C.formatLocalDateTime(C.int64_t(seconds), &buf[0], C.size_t(len(buf))) != 0 {
		if s := C.GoString(&buf[0]); utf8.ValidString(s) {
			return strings.Join(strings.Fields(s), " ")
		}
	}
	return time.Unix(seconds, 0).Format("2 Jan 2006 15:04:05")
}
