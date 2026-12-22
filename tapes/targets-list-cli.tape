state a connected target with leases
$ qits targets list
$ qits targets leases
state a target in maintenance
$ qits targets show --target lab
# No golden master lists the work volumes.
answer GET /system/api/work-volumes [{"ownerApp": "qits-workspaces-goservice", "workKey": "ws-17", "targetId": "00000000-0000-4000-8000-000000000001", "volumeName": "qits-system-runner-work-ws-17-00000000", "purgeRequestedAt": null}]
$ qits targets work-volumes list
state no target
$ qits targets list
$ qits targets create --name lab
