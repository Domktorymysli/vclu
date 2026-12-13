#!@PREFIX@/bin/sh
# Termux:Boot: after the phone starts, keep the CPU awake and start the services (vclu among them)
termux-wake-lock
. @PREFIX@/etc/profile.d/start-services.sh
