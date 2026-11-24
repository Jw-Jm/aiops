# Unmodified, verified publisher binary; no distribution packages are required.
FROM scratch
COPY --chmod=0555 kube-state-metrics /kube-state-metrics
COPY NOTICES /usr/share/licenses/kube-state-metrics/NOTICES
USER 65534:65534
ENTRYPOINT ["/kube-state-metrics"]
