FROM scratch
COPY --chmod=0555 vlagent /vlagent
COPY notices.txt /usr/share/licenses/vlagent/NOTICES
USER 65534:65534
ENTRYPOINT ["/vlagent"]
