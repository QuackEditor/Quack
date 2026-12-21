#define COBJMACROS
#include <windows.h>
#include <shobjidl.h>
#include <stdint.h>

// Keep COM initialization, the operation, and its teardown on one OS thread.
int recycleFile(uint16_t *path) {
    IFileOperation *op = NULL;
    IShellItem *item = NULL;
    BOOL aborted = TRUE;
    HRESULT hr = CoInitializeEx(NULL, COINIT_APARTMENTTHREADED);
    if (FAILED(hr)) return 0;
    hr = CoCreateInstance(&CLSID_FileOperation, NULL, CLSCTX_INPROC_SERVER,
                          &IID_IFileOperation, (void **)&op);
    if (SUCCEEDED(hr))
        hr = IFileOperation_SetOperationFlags(op, FOFX_RECYCLEONDELETE | FOF_NO_UI);
    if (SUCCEEDED(hr))
        hr = SHCreateItemFromParsingName(path, NULL, &IID_IShellItem, (void **)&item);
    if (SUCCEEDED(hr)) hr = IFileOperation_DeleteItem(op, item, NULL);
    if (SUCCEEDED(hr)) hr = IFileOperation_PerformOperations(op);
    if (SUCCEEDED(hr)) hr = IFileOperation_GetAnyOperationsAborted(op, &aborted);
    if (item) IShellItem_Release(item);
    if (op) IFileOperation_Release(op);
    CoUninitialize();
    return SUCCEEDED(hr) && !aborted;
}
