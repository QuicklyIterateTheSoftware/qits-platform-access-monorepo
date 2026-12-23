# Without --target it says which targets need a sign-in.
state a connected target with leases
$ qits targets sign-in
state a connected target with a claude sign-in awaiting its code
$ qits targets sign-in --target 00000000-0000-4000-8000-000000000001 --sign-in 00000000-0000-4000-8000-000000000004 --code made-up --timeout 1s
# --renew signs in again although the login is there.
state a connected target with a claude sign-in awaiting its code
$ qits targets sign-in --target 00000000-0000-4000-8000-000000000001 --renew --timeout 1s
see Paste the code
press Enter
