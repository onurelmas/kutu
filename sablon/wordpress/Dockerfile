FROM docker.io/library/wordpress:php8.4-apache
COPY apache2-kutu /usr/local/bin/apache2-kutu
COPY kur.php /usr/local/share/kutu/kur.php
COPY kutu-wp.conf /etc/apache2/conf-enabled/kutu-wp.conf
RUN chmod 755 /usr/local/bin/apache2-kutu /usr/local/share/kutu && chmod 644 /usr/local/share/kutu/kur.php /etc/apache2/conf-enabled/kutu-wp.conf
# Ad "apache2" ile başlamalı: resmi başlangıç betiği WordPress dosyalarını ancak o zaman hazırlar
CMD ["apache2-kutu"]
