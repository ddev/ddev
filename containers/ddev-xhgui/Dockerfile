FROM ghcr.io/perftools/xhgui:0.25.1 AS ddev-xhgui

# Upstream rebuilds its tags rarely, so pick up Alpine security fixes here
RUN apk upgrade --no-cache && apk add --no-cache bash curl tzdata
ADD /var /var
ADD /etc /etc
RUN echo 'memory_limit=-1' >> $PHP_INI_DIR/conf.d/99-memory-limit.ini
ADD healthcheck.sh /healthcheck.sh
RUN chmod ugo+x /healthcheck.sh
HEALTHCHECK --interval=1s --retries=5 --timeout=120s CMD ["/healthcheck.sh"]
CMD ["sh", "-c", "rm -f /tmp/healthy; nginx -g 'pid /dev/shm/nginx.pid;' && exec php-fpm"]
# ddev-release-marker: v1.25.6
