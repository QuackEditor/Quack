# Inspect and edit bytes

Search a file by text or hex value.

## Read the two columns

Quack checks the first 8 KiB for binary data. The left column shows hex bytes, and the right column shows printable ASCII. Dim dots stand for nonprintable bytes. A literal period (`2E`) stays bright.

Click **Open ↗** at the right of the header to view the saved file in your desktop’s default app. Unsaved edits stay in Quack.

## Change or copy bytes

Click a byte and type two hex digits, or click on the right and type printable characters. Tab switches columns. Each edit overwrites bytes in place and keeps the file length fixed. Escape cancels an unfinished hex pair. Undo, draft recovery and Save work in both columns.

Drag to select bytes in both columns. Ctrl+C copies up to 8 MiB as hex or displayed ASCII, depending on the active column. Ctrl+V accepts pairs such as `41 42` on the left and printable ASCII on the right.

## Find a byte sequence

Press `Ctrl+Alt+F` or choose **Find Hex Bytes** to search for byte values such as `00 FF 41` or `00ff41`. The **HEX** label identifies this mode. Enter a complete pair of digits per byte. F3 and Shift+F3 repeat the search after you close the panel.

Ctrl+F finds literal text across rows, including unsaved edits. Searching for `.` finds only actual periods. Project search skips binary drafts. Ctrl+G accepts a hexadecimal byte offset such as `0x40` or a percentage. **Copy Binary Location** (Ctrl+Shift+C) includes the byte offset, which stays the same when you resize the window.
