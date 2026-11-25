# runtime-root is extracted from the signed, reviewed runtime image by
# scripts/prepare-web-runtime.py. It excludes previous HTML and assets.
FROM scratch
COPY runtime-root/ /
COPY runtime-files.json /usr/share/ops/runtime-files.json
COPY nginx-global.conf /etc/nginx/nginx.conf
COPY web-dist/ /usr/share/nginx/html/
COPY licenses/ /usr/share/ops/licenses/
USER 101:101
EXPOSE 8443
ENTRYPOINT ["/usr/sbin/nginx","-e","/dev/stderr","-g","daemon off;"]
