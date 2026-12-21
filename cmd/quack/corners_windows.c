#define SDL_MAIN_HANDLED
#include <windows.h>
#include <SDL3/SDL.h>
#include <dwmapi.h>

void setNativeCorners(SDL_Window *win, int radius) {
    HWND hwnd = SDL_GetPointerProperty(SDL_GetWindowProperties(win), SDL_PROP_WINDOW_WIN32_HWND_POINTER, NULL);
    if (!hwnd) return;
    // Windows 11 picks the radius at the monitor's DPI. Older systems
    // ignore this preference.
    DWM_WINDOW_CORNER_PREFERENCE preference = radius ? DWMWCP_ROUND : DWMWCP_DONOTROUND;
    DwmSetWindowAttribute(hwnd, DWMWA_WINDOW_CORNER_PREFERENCE,
                          &preference, sizeof(preference));
}
