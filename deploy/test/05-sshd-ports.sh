# SSH ports for UFW and fail2ban: read from sshd -T, port 22 when it cannot tell.
# Mocks are called indirectly by the sourced setup-vds.sh functions; the
# single-quoted scripts are expanded by the inner shell.
# shellcheck disable=SC2016,SC2034,SC2317,SC2329,SC1091
# shellcheck source=lib.sh
source /s/test/lib.sh

# Each case runs the step in a fresh shell with the script's own
# set -Eeuo pipefail, which is where a failing sshd -T used to stop the setup.
step_in_shell() {
  bash -c 'source /s/setup-vds.sh
    ufw() { printf "%s\n" "$*" >> /tmp/ufw.log; }
    systemctl() { return 0; }
    '"$1"'
    setup_firewall >/dev/null 2>&1
    setup_fail2ban >/dev/null 2>&1'
}
mkdir -p /etc/fail2ban/jail.d
jail=/etc/fail2ban/jail.d/dreamer-sshd.local

# sshd -T fails: the setup goes on with port 22
rm -f /tmp/ufw.log "$jail"
t step_in_shell 'sshd() { return 255; }'
t grep -qx 'limit 22/tcp comment SSH' /tmp/ufw.log
t grep -qx 'port     = 22' "$jail"

# sshd -T answers: every port it lists is opened and watched
rm -f /tmp/ufw.log "$jail"
t step_in_shell 'sshd() { printf "port 22\nport 2222\nlistenaddress 0.0.0.0:22\n"; }'
t grep -qx 'limit 22/tcp comment SSH' /tmp/ufw.log
t grep -qx 'limit 2222/tcp comment SSH' /tmp/ufw.log
t grep -qx 'port     = 22,2222' "$jail"

# The real sshd on Ubuntu 24.04: without /run/sshd (no SSH login since boot)
# sshd -T fails; read_sshd_ports creates the directory and gets the answer.
apt-get install -y -qq openssh-server >/dev/null 2>&1
rm -rf /run/sshd
n sshd -T >/dev/null 2>&1
SSH_PORTS=''
read_sshd_ports 2>/dev/null
t [ -d /run/sshd ]
t [ "$SSH_PORTS" = 22 ]
t sshd -t

report
