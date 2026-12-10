# On-disk development temp root for this repo; source it, do not execute.
#
# /tmp is RAM-backed on the dev machine, so development temp files and Go
# work directories live under
# ${XDG_CACHE_HOME:-$HOME/.cache}/net-worth-estimator/tmp instead. An
# explicit non-/tmp TMPDIR (CI, an operator choice) is respected; an unset,
# empty, /tmp-pointing, or canonical-/tmp TMPDIR is redirected to the dev
# temp root. Relative TMPDIR/GOTMPDIR values are absolutized against $PWD.
# NWE_DEV_TMP_ROOT (exported by a parent helper) is accepted only when
# absolute and not under /tmp. The Node twin is scripts/lib/dev-tmp.mjs;
# keep the two definitions in step. Sourcing this file never aborts the
# caller: an unwritable root warns and leaves TMPDIR/GOTMPDIR unchanged.

_nwe_trim() {
	printf '%s' "$1" | sed 's/^[[:space:]]*//;s/[[:space:]]*$//'
}

_nwe_points_at_tmp() {
	case "$1" in
		/tmp | /tmp/* | /private/tmp | /private/tmp/*) return 0 ;;
	esac
	if command -v realpath >/dev/null 2>&1; then
		_nwe_canon=$(realpath -m "$1" 2>/dev/null || printf '%s' "$1")
		case "$_nwe_canon" in
			/tmp | /tmp/* | /private/tmp | /private/tmp/*) return 0 ;;
		esac
	fi
	return 1
}

_nwe_orig_tmpdir="${TMPDIR:-}"
_nwe_orig_gotmpdir="${GOTMPDIR:-}"

_nwe_home=$(_nwe_trim "${HOME:-}")
if [ -z "$_nwe_home" ] && command -v getent >/dev/null 2>&1; then
	_nwe_home=$(getent passwd "$(id -u)" 2>/dev/null | cut -d: -f6)
fi

_nwe_xdg=$(_nwe_trim "${XDG_CACHE_HOME:-}")
_nwe_cache_home=""
case "$_nwe_xdg" in
	/*)
		if ! _nwe_points_at_tmp "$_nwe_xdg"; then
			_nwe_cache_home="$_nwe_xdg"
		fi
		;;
esac
if [ -z "$_nwe_cache_home" ] && [ -n "$_nwe_home" ]; then
	_nwe_cache_home="$_nwe_home/.cache"
fi

_nwe_root=$(_nwe_trim "${NWE_DEV_TMP_ROOT:-}")
case "$_nwe_root" in
	/*) ;;
	*) _nwe_root="" ;;
esac
if [ -n "$_nwe_root" ] && _nwe_points_at_tmp "$_nwe_root"; then
	_nwe_root=""
fi
if [ -z "$_nwe_root" ] && [ -n "$_nwe_cache_home" ]; then
	_nwe_root="$_nwe_cache_home/net-worth-estimator/tmp"
fi

if [ -z "$_nwe_root" ]; then
	printf '%s\n' 'dev-tmp: warning: cannot determine a home directory; leaving TMPDIR and GOTMPDIR unchanged' >&2
else
	NWE_DEV_TMP_ROOT="$_nwe_root"
	export NWE_DEV_TMP_ROOT

	_nwe_tmp=$(_nwe_trim "${TMPDIR:-}")
	case "$_nwe_tmp" in
		"") _nwe_tmp="$_nwe_root" ;;
		/*) ;;
		*) _nwe_tmp="${PWD:-.}/$_nwe_tmp" ;;
	esac
	if _nwe_points_at_tmp "$_nwe_tmp"; then
		_nwe_tmp="$_nwe_root"
	fi
	TMPDIR="$_nwe_tmp"
	export TMPDIR

	_nwe_go=$(_nwe_trim "${GOTMPDIR:-}")
	case "$_nwe_go" in
		"") _nwe_go="$TMPDIR" ;;
		/*) ;;
		*) _nwe_go="${PWD:-.}/$_nwe_go" ;;
	esac
	if _nwe_points_at_tmp "$_nwe_go"; then
		_nwe_go="$TMPDIR"
	fi
	GOTMPDIR="$_nwe_go"
	export GOTMPDIR

	if (umask 077; mkdir -p "$TMPDIR" "$GOTMPDIR") 2>/dev/null; then
		if [ "$TMPDIR" = "$NWE_DEV_TMP_ROOT" ]; then
			chmod 700 "$NWE_DEV_TMP_ROOT" 2>/dev/null || true
		fi

		# Interrupted Go builds leave go-build* work directories behind. A
		# live build keeps refreshing files inside its directory, so only a
		# real directory whose whole tree is untouched for two days goes.
		for _nwe_entry in "$GOTMPDIR"/go-build*; do
			[ -d "$_nwe_entry" ] && [ ! -L "$_nwe_entry" ] || continue
			if [ -z "$(find "$_nwe_entry" ! -mmin +2880 -print 2>/dev/null | head -n 1)" ]; then
				rm -rf "$_nwe_entry" 2>/dev/null || true
			fi
		done
	else
		printf 'dev-tmp: warning: cannot create %s; leaving TMPDIR and GOTMPDIR unchanged\n' "$NWE_DEV_TMP_ROOT" >&2
		if [ -n "$_nwe_orig_tmpdir" ]; then
			TMPDIR="$_nwe_orig_tmpdir"
			export TMPDIR
		else
			unset TMPDIR
		fi
		if [ -n "$_nwe_orig_gotmpdir" ]; then
			GOTMPDIR="$_nwe_orig_gotmpdir"
			export GOTMPDIR
		else
			unset GOTMPDIR
		fi
		unset NWE_DEV_TMP_ROOT
	fi
fi

unset _nwe_orig_tmpdir _nwe_orig_gotmpdir _nwe_home _nwe_xdg _nwe_cache_home \
	_nwe_root _nwe_tmp _nwe_go _nwe_entry _nwe_canon
unset -f _nwe_trim _nwe_points_at_tmp
