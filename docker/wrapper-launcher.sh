#!/bin/bash
# /app/bin/remote-llama and /app/bin/docker-llama: run the live copy from the
# mounted setup folder (/app/setup, edited on the host without a rebuild) when
# there is one, else the copy shipped in the image. The folder mount, unlike a
# single-file mount, keeps working when the file is replaced.
name=$(basename "$0")
for f in "/app/setup/$name.sh" "/app/lib/$name.sh"; do
	if [[ -r "$f" ]]; then
		exec /bin/bash "$f" "$@"
	fi
	[[ -e "$f" ]] && echo "$name: cannot read $f, trying the next copy" >&2
done
echo "$name: no $name.sh in /app/setup or /app/lib" >&2
exit 127
