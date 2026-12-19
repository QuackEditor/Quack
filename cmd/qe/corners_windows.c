#define SDL_MAIN_HANDLED
#include <SDL.h>
#include <SDL_syswm.h>
#include <dwmapi.h>

void setNativeCorners(SDL_Window *win, int radius) {
    SDL_SysWMinfo info;
    SDL_VERSION(&info.version);
    if (!SDL_GetWindowWMInfo(win, &info) || info.subsystem != SDL_SYSWM_WINDOWS) return;
    // Windows 11 picks the radius at the monitor's DPI. Older systems
    // ignore this preference.
    DWM_WINDOW_CORNER_PREFERENCE preference = radius ? DWMWCP_ROUND : DWMWCP_DONOTROUND;
    DwmSetWindowAttribute(info.info.win.window, DWMWA_WINDOW_CORNER_PREFERENCE,
                          &preference, sizeof(preference));
}
