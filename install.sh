#!/bin/sh
set -eu

repo=https://github.com/Junnyyy/himem
installed=$HOME/.himem/bin/himem
typed='~/.himem/bin/himem'
tmp=

styles() {
	colour='' bold='' dim='' off='' yellow='' red='' width=80
	[ -t 1 ] && [ -n "${TERM:-}" ] && [ "${TERM:-}" != dumb ] && [ -z "${NO_COLOR:-}" ] || return 0
	colour=yes
	esc=$(printf '\033')
	bold="${esc}[1m" dim="${esc}[2m" off="${esc}[0m"
	case ${COLORTERM:-} in
	truecolor | 24bit)
		yellow="${esc}[48;2;255;201;31;38;2;12;12;12m"
		red="${esc}[48;2;255;59;20;38;2;12;12;12m"
		;;
	*)
		yellow="${esc}[48;5;220;38;5;16m"
		red="${esc}[48;5;202;38;5;16m"
		;;
	esac
	size=$( (stty size </dev/tty) 2>/dev/null) || size=
	case ${size##* } in
	'' | *[!0-9]*) ;;
	*) if [ "${size##* }" -ge 30 ] && [ "${size##* }" -lt 80 ]; then width=${size##* }; fi ;;
	esac
}

wrap() {
	if [ -z "$colour" ]; then
		printf '%s\n' "$1"
		return
	fi
	printf '%s\n' "$1" | awk -v width="$width" -v column="$2" -v margin="${3:-}" '{
		if (margin == "") margin = sprintf("%" column "s", "")
		at = column
		for (i = 1; i <= NF; i++) {
			if (at > column && at + 1 + length($i) > width) {
				printf "\n%s", margin
				at = column
			} else if (at > column) {
				printf " "
				at++
			}
			printf "%s", $i
			at += length($i)
		}
		print ""
	}'
}

row() {
	case $1$colour in
	ok) printf '  ok    %s\n' "$2" ;;
	fail) printf '  FAIL  %s\n' "$2" ;;
	skip*) printf '  %sskip  %s%s\n' "$dim" "$(wrap "$2" 8)" "$off" ;;
	okyes) printf '%s%s\n' "  $yellow  $off  " "$(wrap "$2" 6 "  $yellow  $off  ")" ;;
	failyes) printf '%sFAIL  %s\n' "  $red  $off  " "$(wrap "$2" 12 "  $red  $off        ")" ;;
	esac
}

block() {
	if [ -n "$colour" ]; then
		printf '  %s%s %s %s  %s\n' "$bold" "$1" "$2" "$off" "$(wrap "$3" $((${#2} + 6)))"
	else
		printf '  %s  %s\n' "$2" "$3"
	fi
}

section() {
	printf '\n  %s%s%s\n' "$bold" "$1" "$off"
}

stop() {
	[ -t 2 ] || colour='' bold='' off='' red=''
	{
		printf '\n'
		block "$red" Stopped "$1 Nothing was changed."
		printf '\n'
	} >&2
	exit 1
}

cleanup() {
	if [ -n "$tmp" ]; then rm -rf "$tmp"; fi
}

on_this_mac() {
	[ "$(uname -s)" = Darwin ] || stop 'himem runs only on macOS. Run this on a Mac.'
	# Under Rosetta, uname -m says x86_64 on a Mac with Apple silicon.
	[ "$(/usr/sbin/sysctl -n hw.optional.arm64 2>/dev/null)" = 1 ] ||
		stop 'himem needs a Mac with Apple silicon.'
}

fetch() {
	curl -fsSL --proto '=https' --proto-redir '=https' --connect-timeout 10 --retry 2 "$@"
}

find_latest() {
	url=$(fetch -I -o /dev/null -w '%{url_effective}' "$repo/releases/latest") ||
		stop 'Could not find the latest himem on GitHub. Check your connection, then run this again.'
	case $url in
	*/releases/tag/?*) tag=${url##*/releases/tag/} ;;
	*) stop "himem has no release yet. Build it from source: $repo" ;;
	esac
}

compare() {
	state=fresh had=
	if [ -f "$installed" ] && [ -x "$installed" ]; then
		state=old
		had=$("$installed" version </dev/null 2>/dev/null) || had=
		if [ "$had" = "$tag" ]; then state=current; fi
	fi
}

title() {
	case $state in
	fresh) says="Installing $tag" ;;
	old) says="Updating ${had:+$had }to $tag" ;;
	current) says="$tag is the latest version" ;;
	esac
	printf '\n'
	block "$yellow" himem "$says"
}

clear_row() {
	if [ -n "$colour" ]; then printf '\r\033[K'; fi
}

give_up() {
	clear_row
	if [ -s "$tmp/err" ]; then cat "$tmp/err" >&2; fi
	stop "$1"
}

download() {
	tmp=$(mktemp -d /tmp/himem.XXXXXX) ||
		stop 'Could not make a folder in /tmp. Free some disk space, then run this again.'
	archive=himem_${tag}_darwin_arm64.tar.gz
	section Download
	if [ -n "$colour" ]; then printf '  %sDownloading…%s' "$dim" "$off"; fi
	for file in "$archive" checksums.txt; do
		fetch -o "$tmp/$file" "$repo/releases/download/$tag/$file" 2>"$tmp/err" ||
			give_up "Could not download himem $tag. Run this again."
	done
	wanted=$(awk -v name="$archive" '$2 == name { print $1 }' "$tmp/checksums.txt")
	got=$(/usr/bin/shasum -a 256 "$tmp/$archive")
	[ "$wanted" = "${got%% *}" ] ||
		give_up "The checksum of himem $tag does not match, so the download is broken or has been changed. Run this again."
	/usr/bin/tar -xzf "$tmp/$archive" -C "$tmp" himem 2>"$tmp/err" ||
		give_up "Could not unpack himem $tag. Run this again."
	clear_row
	row ok "himem $tag, and its checksum matches"
}

# himem names itself by its path in what it prints, and the unpacked one is about to go.
rename() {
	if [ -z "$tmp" ]; then
		cat
		return
	fi
	real=$(cd "$tmp" && pwd -P)
	sed -e "s|$real/himem|$typed|g" -e "s|$tmp/himem|$typed|g"
}

install_rows() {
	while IFS= read -r line; do
		case $line in
		'himem: '*) row fail "$line" ;;
		'Skipped '*) row skip "${line#Skipped }" ;;
		'Left '* | 'Not working yet'*) row skip "$line" ;;
		*) row ok "$line" ;;
		esac
	done
}

set_up() {
	section 'Set up'
	status=0
	# Under curl | bash, stdin is the rest of this script.
	said=$("$1" install </dev/null 2>&1) || status=$?
	if [ "$status" != 0 ]; then
		printf '%s\n' "$said" | rename | install_rows
		printf '\n'
		block "$red" 'Not ready' 'Correct that, then run the same command again.'
		printf '\n'
		exit 1
	fi
	# Doctor and the closing words say these better.
	kept=$(printf '%s\n' "$said" | sed -e '/^Left /d' -e '/^Not working yet/d' -e '/^himem is /d' -e '/^$/d')
	if [ "$state" = fresh ]; then
		kept=$(printf '%s\n' "$kept" | sed -e '/^Created ~\/\.himem\/bin\/himem$/b' -e '/^Created ~\/\.himem/d')
	fi
	if [ -z "$kept" ]; then
		row ok 'Nothing to change'
	else
		printf '%s\n' "$kept" | rename | install_rows
	fi
}

check() {
	section Check
	{ "$installed" doctor </dev/null 2>&1 || echo "doctor-exit $?"; } | judge
}

judge() {
	passed=0 failed=0 ended='' agent=''
	while IFS= read -r line; do
		case $line in
		'ok    '*)
			passed=$((passed + 1))
			case $line in *'finds the shims'*) agent=yes ;; esac
			line=${line#ok    }
			case $line in
			'a '*) line="A ${line#a }" ;;
			'the '*) line="The ${line#the }" ;;
			esac
			row ok "$line"
			;;
		'skip  '*) row skip "${line#skip  }" ;;
		'himem: failed checks: '*) ;;
		'doctor-exit '*) ended=${line#doctor-exit } ;;
		'') ;;
		*)
			failed=$((failed + 1))
			row fail "${line#FAIL  }"
			;;
		esac
	done
	if [ "$failed" = 0 ] && { [ -n "$ended" ] || [ "$passed" = 0 ]; }; then
		failed=1
		row fail "doctor stopped before it finished, with exit status ${ended:-0}."
	fi
	printf '\n'
	if [ "$failed" != 0 ]; then
		says='line says'
		if [ "$failed" -gt 1 ]; then says='lines say'; fi
		block "$red" 'Not ready' "Do what the FAIL $says, then check again:"
		printf '\n  %s doctor\n\n' "$typed"
		return 1
	fi
	if [ -z "$agent" ]; then
		block "$yellow" Installed 'himem found no agent on this Mac. Install Claude Code, Codex, or OpenCode, then run this again.'
	else
		ready
	fi
	printf '\n'
}

ready() {
	case $state in
	fresh)
		block "$yellow" Ready 'Start a new agent session. Its builds go through himem.'
		printf '\n  %s top        %swatch what runs and what waits%s\n' "$typed" "$dim" "$off"
		printf '  %s uninstall  %stake it all out again%s\n' "$typed" "$dim" "$off"
		;;
	old)
		block "$yellow" Ready "Start new agent sessions to use $tag. If the old himem is running, it stops once it has been idle for 5 minutes."
		;;
	current) block "$yellow" Ready 'You have the latest himem.' ;;
	esac
}

main() {
	styles
	trap cleanup EXIT
	trap 'exit 129' HUP
	trap 'exit 130' INT
	trap 'exit 143' TERM
	on_this_mac
	find_latest
	compare
	title
	if [ "$state" = current ]; then
		set_up "$installed"
	else
		download
		set_up "$tmp/himem"
	fi
	check
}

# This stays the last line, so that a download that is cut off runs nothing.
main "$@"
