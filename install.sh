#!/bin/sh
# Root olarak: sh install.sh  (SSH ayarlarına ve disklere dokunmaz)
set -eu
if [ -f /var/lib/kutu/parola ] && [ -t 0 ]; then
    echo "Kutu zaten kurulu."
    echo "  1) Ayarları koru, güncelle (varsayılan)"
    echo "  2) Ayarları sıfırla ve yeniden kur (uygulamalar ve yedekler silinmez)"
    printf "Seçim [1]: "; read -r secim
    if [ "$secim" = 2 ]; then
        rm -f /var/lib/kutu/parola /var/lib/kutu/totp /var/lib/kutu/kurtarma /var/lib/kutu/ag.json /var/lib/kutu/sistem-terminali /var/lib/kutu/dis-hedef
    fi
fi
if command -v apt-get >/dev/null; then apt-get update; apt-get install -y podman
elif command -v dnf >/dev/null; then dnf install -y podman
elif command -v pacman >/dev/null; then pacman -S --needed --noconfirm podman
elif command -v zypper >/dev/null; then zypper install -y podman
elif command -v apk >/dev/null; then
    sed -i '/community/s/^#//' /etc/apk/repositories
    apk update; apk add podman
else echo "Desteklenmeyen dağıtım: podman'ı elle kurun."; exit 1
fi
# catatonit: konteynerlerin düzgün kapanması için (yoksa Kutu onsuz çalışır)
if command -v apt-get >/dev/null; then apt-get install -y catatonit || true; fi
# Kopia (yedekleme) dağıtım depolarında yok, kendi deposundan kurulur
if ! command -v kopia >/dev/null; then
    if command -v apt-get >/dev/null; then
        apt-get install -y curl gpg
        mkdir -p /etc/apt/keyrings
        curl -fsSL https://kopia.io/signing-key | gpg --dearmor --yes -o /etc/apt/keyrings/kopia-keyring.gpg
        echo "deb [signed-by=/etc/apt/keyrings/kopia-keyring.gpg] http://packages.kopia.io/apt/ stable main" > /etc/apt/sources.list.d/kopia.list
        apt-get update; apt-get install -y kopia
    else echo "UYARI: kopia'yı elle kurun (https://kopia.io), yoksa yedek ve güncelleme çalışmaz."
    fi
fi
mkdir -p /var/lib/kutu /usr/local/bin
# Betiğin yanında derlenmiş kutud varsa kurulur
if [ -f "$(dirname "$0")/kutud" ]; then
    install -m 755 "$(dirname "$0")/kutud" /usr/local/bin/kutud
elif [ ! -x /usr/local/bin/kutud ]; then
    echo "kutud bulunamadı: önce 'go build -o kutud .' ile derleyip bu betiğin yanına koyun."; exit 1
fi

if [ -d /run/systemd/system ]; then
    cat > /etc/systemd/system/kutud.service <<'UNIT'
[Unit]
Description=Kutu
After=network-online.target
Wants=network-online.target
[Service]
ExecStart=/usr/local/bin/kutud
Restart=always
[Install]
WantedBy=multi-user.target
UNIT
    # Kapanışta konteynerleri düzgün durduran birim
    mkdir -p /etc/systemd/system/libpod-.scope.d
    printf '[Unit]\nBefore=kutu-kapanis.service\n' > /etc/systemd/system/libpod-.scope.d/kutu.conf
    cat > /etc/systemd/system/kutu-kapanis.service <<'UNIT'
[Unit]
Description=Kutu uygulamalarini duzgun durdurur
After=network.target dbus.service
[Service]
Type=oneshot
RemainAfterExit=yes
ExecStart=/bin/rm -f /run/kutu-kapali
ExecStop=/usr/local/bin/kutud kapat
TimeoutStopSec=600
[Install]
WantedBy=multi-user.target
UNIT
    systemctl daemon-reload
    systemctl enable --now kutud kutu-kapanis
    systemctl restart kutud # çalışıyorsa yeni sürüme geçsin
elif command -v rc-update >/dev/null; then
    cat > /etc/init.d/kutud <<'SERVICE'
#!/sbin/openrc-run
command=/usr/local/bin/kutud
supervisor=supervise-daemon
depend() {
    need net localmount
}
SERVICE
    chmod +x /etc/init.d/kutud
    rc-update add cgroups
    rc-service cgroups start
    rc-update add kutud
    rc-service kutud restart
else echo "Desteklenmeyen servis yöneticisi."; exit 1
fi
echo "Kurulum tamam."
# Panel henüz kurulmadıysa kurulum sayfasını 15 dakika açar (kuruluysa komut reddeder)
/usr/local/bin/kutud kurulum-ac 2>/dev/null || true
