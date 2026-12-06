# Backup image for the self-hosted stack: pg_dump 16 (matches the db service) plus restic and linchpin-backup.sh.
# Published by .github/workflows/release.yml as ghcr.io/lawyerlabs/linchpin/backup:<version>.
# Both base images are pinned to a version and a multi-arch digest; nothing is installed at runtime.
FROM restic/restic:0.20.0@sha256:93999df80d4ac6cb148e82d2ef1fe6a81996f17ff535e772723538211b31555a AS restic

FROM postgres:16.16-alpine3.24@sha256:f2f98726820d0342055351c6e9d36e705f5bfffb3dd53ff556325114b08afb6d
COPY --from=restic /usr/bin/restic /usr/local/bin/restic
COPY linchpin-backup.sh /usr/local/bin/linchpin-backup
RUN restic version && pg_dump --version && command -v flock
ENTRYPOINT ["/usr/local/bin/linchpin-backup"]
CMD ["daemon"]
