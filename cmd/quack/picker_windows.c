#define COBJMACROS
#define SDL_MAIN_HANDLED
#include <windows.h>
#include <shobjidl.h>
#include <stdint.h>
#include <stdbool.h>
#include <SDL3/SDL.h>

int pickProjectPath(void *window, bool workspace, uint16_t **result) {
    HWND hwnd = SDL_GetPointerProperty(SDL_GetWindowProperties(window), SDL_PROP_WINDOW_WIN32_HWND_POINTER, NULL);
    if (!hwnd) return 0;

    IFileOpenDialog *dialog = NULL;
    IShellItem *item = NULL;
    DWORD options;
    HRESULT hr = CoInitializeEx(NULL, COINIT_APARTMENTTHREADED);
    if (FAILED(hr)) return 0;
    hr = CoCreateInstance(&CLSID_FileOpenDialog, NULL, CLSCTX_INPROC_SERVER,
                          &IID_IFileOpenDialog, (void **)&dialog);
    if (SUCCEEDED(hr)) hr = IFileOpenDialog_GetOptions(dialog, &options);
    if (SUCCEEDED(hr))
        hr = IFileOpenDialog_SetOptions(dialog, options | (workspace ? FOS_FILEMUSTEXIST : FOS_PICKFOLDERS) | FOS_FORCEFILESYSTEM | FOS_PATHMUSTEXIST);
    const COMDLG_FILTERSPEC filter = { L"Quack workspaces", L"*.quack-workspace" };
    if (SUCCEEDED(hr) && workspace) hr = IFileOpenDialog_SetFileTypes(dialog, 1, &filter);
    if (SUCCEEDED(hr) && workspace) hr = IFileOpenDialog_SetTitle(dialog, L"Open Workspace");
    if (SUCCEEDED(hr)) hr = IFileOpenDialog_Show(dialog, hwnd);
    if (SUCCEEDED(hr)) hr = IFileOpenDialog_GetResult(dialog, &item);
    if (SUCCEEDED(hr)) hr = IShellItem_GetDisplayName(item, SIGDN_FILESYSPATH, (PWSTR *)result);
    if (item) IShellItem_Release(item);
    if (dialog) IFileOpenDialog_Release(dialog);
    CoUninitialize();
    return SUCCEEDED(hr) || hr == HRESULT_FROM_WIN32(ERROR_CANCELLED);
}

void freeFolder(uint16_t *path) { CoTaskMemFree(path); }
