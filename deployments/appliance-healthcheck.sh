#!/bin/bash
set -euo pipefail

ready_file=/run/postgresql/gao-services
mapfile -t pids < "$ready_file"
expected=3
if [[ ${GAO_APPLIANCE_DISPATCH_ENABLED:-} == true ]]; then expected=2; fi
[[ ${#pids[@]} -eq $expected ]]
for pid in "${pids[@]}"; do
    [[ $pid =~ ^[1-9][0-9]*$ ]]
    kill -0 "$pid"
done

exec 3<>/dev/tcp/127.0.0.1/8080
printf 'GET /readyz HTTP/1.0\r\n\r\n' >&3
read -r status <&3
[[ $status == 'HTTP/1.0 200 '* && -f $ready_file ]]
