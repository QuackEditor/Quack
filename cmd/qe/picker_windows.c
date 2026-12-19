#define COBJMACROS
#define SDL_MAIN_HANDLED
#include <windows.h>
#include <shobjidl.h>
#include <stdint.h>
#include <SDL.h>
#include <SDL_syswm.h>

int pickFolder(void *window, uint16_t **result) {
    SDL_SysWMinfo info;
    SDL_VERSION(&info.version);
    if (!SDL_GetWindowWMInfo((SDL_Window *)window, &info)) return 0;

    IFileOpenDialog *dialog = NULL;
    IShellItem *item = NULL;
    DWORD options;
    HRESULT hr = CoInitializeEx(NULL, COINIT_APARTMENTTHREADED);
    if (FAILED(hr)) return 0;
    hr = CoCreateInstance(&CLSID_FileOpenDialog, NULL, CLSCTX_INPROC_SERVER,
                          &IID_IFileOpenDialog, (void **)&dialog);
    if (SUCCEEDED(hr)) hr = IFileOpenDialog_GetOptions(dialog, &options);
    if (SUCCEEDED(hr))
        hr = IFileOpenDialog_SetOptions(dialog, options | FOS_PICKFOLDERS | FOS_FORCEFILESYSTEM | FOS_PATHMUSTEXIST);
    if (SUCCEEDED(hr)) hr = IFileOpenDialog_Show(dialog, info.info.win.window);
    if (SUCCEEDED(hr)) hr = IFileOpenDialog_GetResult(dialog, &item);
    if (SUCCEEDED(hr)) hr = IShellItem_GetDisplayName(item, SIGDN_FILESYSPATH, (PWSTR *)result);
    if (item) IShellItem_Release(item);
    if (dialog) IFileOpenDialog_Release(dialog);
    CoUninitialize();
    return SUCCEEDED(hr) || hr == HRESULT_FROM_WIN32(ERROR_CANCELLED);
}

void freeFolder(uint16_t *path) { CoTaskMemFree(path); }
