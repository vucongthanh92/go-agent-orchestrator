# Sourced by the appliance entrypoint after dropping privileges.

private_directory() {
    local path=$1
    if [[ ! -e $path && ! -L $path ]]; then
        mkdir -m 0700 -- "$path"
    fi
    if [[ -L $path || ! -d $path || ! -O $path || $(stat -c '%a' -- "$path") != 700 ]]; then
        echo 'Appliance state requires private directories owned by the service user' >&2
        return 1
    fi
}

private_directory "$state_dir"
for name in config keys journal; do
    private_directory "$state_dir/$name"
done

initialize_credential_key() (
    umask 077
    local key=$GAO_CREDENTIAL_KEY_FILE
    local marker="$PGDATA/.gao-key-initialized"
    local temp_key=''
    local fingerprint temp_marker

    if [[ ! -e $key && ! -L $key ]]; then
        if [[ -e $marker || -L $marker ]]; then
            echo 'Appliance credential key is missing. Restore the paired state volume.' >&2
            return 1
        fi
        temp_key=$(mktemp "$state_dir/keys/.credential.XXXXXXXX")
        trap 'rm -f -- "$temp_key"' EXIT
        openssl rand -hex 32 > "$temp_key"
        sync "$temp_key"
        # Publish atomically without replacing an existing key.
        ln -T -- "$temp_key" "$key"
        rm -f -- "$temp_key"
        trap - EXIT
        sync "$state_dir/keys"
    fi
    if [[ -L $key || ! -f $key || ! -O $key || $(stat -c '%a:%s' -- "$key") != 600:65 ]] ||
        ! LC_ALL=C grep -Eq '^[[:xdigit:]]{64}$' "$key"; then
        echo 'Appliance credential key is invalid or has unsafe permissions' >&2
        return 1
    fi

    fingerprint=$(sha256sum < "$key")
    if [[ ! -e $marker && ! -L $marker ]]; then
        temp_marker=$(mktemp "$PGDATA/.gao-key-marker.XXXXXXXX")
        trap 'rm -f -- "$temp_marker"' EXIT
        printf '%s\n' "$fingerprint" > "$temp_marker"
        sync "$temp_marker"
        ln -T -- "$temp_marker" "$marker"
        rm -f -- "$temp_marker"
        trap - EXIT
        sync "$PGDATA"
    fi
    if [[ -L $marker || ! -f $marker || ! -O $marker || $(stat -c '%a' -- "$marker") != 600 ]] ||
        [[ $(< "$marker") != "$fingerprint" ]]; then
        echo 'Appliance credential key does not match the database volume' >&2
        return 1
    fi
)

initialize_credential_key
