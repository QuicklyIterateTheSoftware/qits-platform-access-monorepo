state a worker with a memory request
# A worker's memory status and requests.
$ qits workers memory show
$ qits workers memory list
# Asking the desk for more memory, answering a request, and releasing a grant.
$ qits workers memory request --gb 8 --item contract-00000001-9 --reason "running full suite"
$ qits workers memory grant --id 00000000-0000-4000-8000-0000000000d1 --reason "node has room"
$ qits workers memory refuse --id 00000000-0000-4000-8000-0000000000d1 --reason "serialize with flock first"
$ qits workers memory release --item contract-00000001-10
