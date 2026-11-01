#!/bin/sh
# Emit nginx `set` variables for the /__pulse_session SSO bridge from the
# PULSE_SESSION_TOKEN env (k8s Secret projection). Runs via the image's
# docker-entrypoint.d (lexicographic, before nginx starts).
set -eu
dir=/etc/nginx/pulse
mkdir -p "$dir"
if [ -n "${PULSE_SESSION_TOKEN:-}" ]; then
  cat > "$dir/session_vars.conf" <<EOF
set \$pulse_session_token_present 1;
set \$pulse_session_token_raw "${PULSE_SESSION_TOKEN}";
EOF
else
  cat > "$dir/session_vars.conf" <<'EOF'
set $pulse_session_token_present 0;
set $pulse_session_token_raw "";
EOF
fi
