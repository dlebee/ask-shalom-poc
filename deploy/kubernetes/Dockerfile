# Built by kind.sh from a binary cross-compiled on the host: no base image to pull.
FROM scratch
COPY bin/controller-k8s /controller-k8s
USER 65532:65532
ENTRYPOINT ["/controller-k8s"]
