#!/usr/bin/env bash
# Run the given command with its args, then stay in an interactive shell so you can keep typing
# (e.g. `cswap switch ...` after `cswap list`). Type `exit` or close the tab when done.
"$@"
code=$?
echo
if [ "$code" -eq 0 ]; then echo "[OK] xong - go tiep lenh, hoac Ctrl+D de dong tab"; else echo "[LOI] exit $code - go tiep lenh, hoac Ctrl+D de dong tab"; fi
exec bash -i
