state an apk with two versions
$ qits artifacts apk list
$ qits artifacts apk list --name contract-apk
# The golden master has no bytes, so what comes is not what the store lists.
$ qits artifacts apk download --name contract-apk --out .
state a provider whose deployed consumers publish pacts
answer GET /artifacts/maven/maven/eu/wohlben/qits/contract-service-pacts-contract-provider-service/2026.1028.235307/contract-service-pacts-contract-provider-service-2026.1028.235307.jar pacts.jar
answer GET /artifacts/maven/maven/eu/wohlben/qits/contract-service-pacts-contract-provider-service/2026.1030.200000/contract-service-pacts-contract-provider-service-2026.1030.200000.jar pacts.jar
$ qits artifacts fetch deployed-pacts --provider contract-provider-service --out pacts
$ find pacts -type f | sort
answer GET /artifacts/api/repositories/ci-baselines/blobs/dbad7c2701e125722e05e741d19bb137366b03b33a86e531c743c144638eb7ee picture.png
$ mkdir -p .baselines/docs; echo "sha256:dbad7c2701e125722e05e741d19bb137366b03b33a86e531c743c144638eb7ee 18" > .baselines/docs/a.png.ref; qits artifacts baselines pull --verbose
