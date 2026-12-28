#!/bin/sh
# Apply CAP_NET_RAW so PingPal can open a raw ICMP socket without root.
# Restricted containers may lack setcap or permission to set file capabilities.
if command -v setcap >/dev/null 2>&1; then
	setcap cap_net_raw+ep /usr/bin/pingpal >/dev/null 2>&1 || true
fi
exit 0
