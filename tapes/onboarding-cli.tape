state an active device token
$ qits onboarding audit --token-id 00000000-0000-4000-8000-000000000001
$ qits onboarding tokens revoke 00000000-0000-4000-8000-000000000001
$ qits onboarding tokens list
state a revoked device token
$ qits onboarding tokens revoke 00000000-0000-4000-8000-000000000001
state no onboarding tokens
$ qits onboarding tokens list
$ qits onboarding tokens mint --kind workstation --label phone
