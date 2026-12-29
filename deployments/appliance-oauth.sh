# Prefer an explicit Compose credential pair, then the private volume file.
oauth_file="$state_dir/config/github-oauth"
oauth_settings=()
if [[ -n ${GAO_GITHUB_CLIENT_ID:-} || -n ${GAO_GITHUB_CLIENT_SECRET:-} ]]; then
    oauth_settings=("${GAO_GITHUB_CLIENT_ID:-}" "${GAO_GITHUB_CLIENT_SECRET:-}")
fi
unset LOCAL_GITHUB_LOGIN GAO_GITHUB_CLIENT_ID GAO_GITHUB_CLIENT_SECRET

if (( ${#oauth_settings[@]} == 0 )) && [[ -e $oauth_file || -L $oauth_file ]]; then
    if [[ -L $oauth_file || ! -f $oauth_file || ! -O $oauth_file ||
          $(stat -c '%a' -- "$oauth_file") != 600 ||
          $(stat -c '%s' -- "$oauth_file") -gt 4096 ]]; then
        echo 'GitHub OAuth configuration requires a private regular file owned by the service user' >&2
        exit 1
    fi
    mapfile -t oauth_settings < "$oauth_file"
    if (( ${#oauth_settings[@]} == 0 )); then
        echo 'GitHub OAuth configuration is empty' >&2
        exit 1
    fi
fi

if (( ${#oauth_settings[@]} )); then
    if [[ ${#oauth_settings[@]} -ne 2 ||
          ! ${oauth_settings[0]} =~ ^[a-zA-Z0-9_.-]+$ ||
          ! ${oauth_settings[1]} =~ ^[a-zA-Z0-9_.-]+$ ]]; then
        echo 'GitHub OAuth configuration requires a valid client ID and client secret' >&2
        exit 1
    fi
fi
