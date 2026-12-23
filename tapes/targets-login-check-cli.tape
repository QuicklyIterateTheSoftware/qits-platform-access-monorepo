# The recorded target never reports a new login, so its check ends at the timeout.
state a connected target with leases
$ qits targets login-check --timeout 1s
state a connected target
$ qits targets login-check --target 00000000-0000-4000-8000-000000000001 --timeout 1s
# A target that cannot be asked is skipped.
state a declared target
$ qits targets login-check
$ qits targets login-check -o json
$ qits targets login-check --target 00000000-0000-4000-8000-000000000001
