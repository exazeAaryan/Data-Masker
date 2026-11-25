# MaskVault

Native desktop app (Go + Fyne) for masking sensitive CSV data before using AI.
No vault file: all masking is derived from your password (PBKDF2-HMAC-SHA256,
600k iterations) and is exactly reversible.

## Masking modes
| Mode | Effect | Preserved for the AI |
|---|---|---|
| Text / ID | NIST FF1 format-preserving encryption; digits->digits, a-z->a-z, A-Z->A-Z, punctuation kept | formats, equality, grouping |
| Number (scale only) | y = k*x, k = large secret integer, decimals kept | ratios, shares, growth rates, ordering, additivity |
| Date (keep month) | year+month real, day rotated within the month | monthly/quarterly/yearly groupings |
| Date (shift) | every date moved by a secret number of days | intervals between dates |

## Recommended workflow for dashboards on Azure
1. Open CSV -> Set password (>=10 chars) -> tick **Encrypt** on sensitive columns -> **Apply**.
2. **Export AI pack...**: schema + 20 masked rows + a ready prompt. Paste into the AI.
3. The AI writes the dashboard code from the schema. Deploy it on Azure against
   your REAL data in your own tenant. It shows exact figures; no unmasking needed.
4. If you ever need to restore a masked CSV: **Save CSV...** writes a `.mvprofile`
   beside it (column names, modes, password fingerprint; no data, no secrets).
   Later: Open the file -> **Load profile...** -> same password -> **Decrypt** -> **Apply**.
   Decrypt is enabled only for columns the profile marks as masked.

## Limits (be aware)
- The password is the only protection. Use a long passphrase. A wrong password
  yields garbage; the profile fingerprint detects it inside the app.
- Scale-only numbers hide magnitude, not shape. If someone knows one real value
  of a column, they can derive the scale factor. Do not publish masked CSVs.
- Equal values stay equal (needed for grouping), so frequency patterns remain visible.
- Text runs shorter than 5 letters / 6 digits use a weaker keyed shift (FF1 forbids tiny domains).
- Names inside free-text cells are masked per character, not as entities.
- Numbers must be plain (`1234.50`); strip currency symbols and thousand separators first.
- Masked data and sample rows are still your data: check your compliance rules for
  whatever you send to any AI service.

## Build
Go 1.22+, a C compiler and OpenGL dev libs (Fyne uses cgo).
- Windows: MSYS2 / TDM-GCC. macOS: `xcode-select --install`. Linux: `sudo apt install gcc libgl1-mesa-dev xorg-dev`

    go mod tidy
    go test ./internal/...
    go run .
    go install fyne.io/fyne/v2/cmd/fyne@latest
    fyne package -os windows        # or darwin / linux

Tests cover FF1 against the official NIST vectors, shape preservation,
round trips for every mode, ratio/additivity preservation and month stability.
