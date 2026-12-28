#!/bin/sh
# Yeni sürümü denetler, kurar; panel açılmazsa eski sürüme döner.
set -eu
cd "$(dirname "$0")"
export CGO_ENABLED=0
BIN=/usr/local/bin/kutud
say() { printf '\n[%s/6] %s\n' "$1" "$2"; }
up() {
    for i in $(seq 1 20); do
        sleep 1
        curl -skf -o /dev/null https://localhost:8443 && return 0
        printf '.'
    done
    return 1
}
trap 'c=$?; [ $c -eq 0 ] || echo "DAĞITIM TAMAMLANMADI. Yukarıdaki ilk hatayı gönderin."' EXIT

say 1 "Kaynak kod yedekleniyor"
mkdir -p yedek
tar -czf "yedek/$(date +%F_%H-%M-%S).tar.gz" --exclude=./yedek --exclude=./kutud .
say 2 "Kod denetleniyor (go vet). Çalışan panele henüz dokunulmadı"
go vet ./...
say 3 "Testler çalışıyor (go test)"
go test ./...
if ! command -v catatonit >/dev/null && [ ! -x /usr/libexec/podman/catatonit ] && command -v apt-get >/dev/null; then
    echo "Düzgün kapanma için gereken catatonit kuruluyor"
    sudo apt-get install -y catatonit || echo "UYARI: catatonit kurulamadı"
fi
say 4 "Derleniyor"
go build -o kutud .
say 5 "Yeni sürüm kuruluyor, panel servisi yeniden başlatılıyor"
if sudo test -x $BIN; then sudo cp -p $BIN $BIN.eski; fi
sudo install -m 755 kutud $BIN
sudo systemctl restart kutud || true
# Kapanışta konteynerleri düzgün durduran birim. Konteyner kapsamları bu birimden
# önce "Before" ile sıralanır, böylece systemd onları ancak ExecStop bittikten sonra kapatır.
sudo mkdir -p /etc/systemd/system/libpod-.scope.d
printf '[Unit]\nBefore=kutu-kapanis.service\n' | sudo tee /etc/systemd/system/libpod-.scope.d/kutu.conf >/dev/null
sudo tee /etc/systemd/system/kutu-kapanis.service >/dev/null <<UNIT
[Unit]
Description=Kutu uygulamalarini duzgun durdurur
After=network.target dbus.service

[Service]
Type=oneshot
RemainAfterExit=yes
ExecStart=/bin/rm -f /run/kutu-kapali
ExecStop=$BIN kapat
TimeoutStopSec=600

[Install]
WantedBy=multi-user.target
UNIT
sudo systemctl daemon-reload
sudo systemctl enable --now kutu-kapanis
say 6 "Panelin açılması bekleniyor"
if up; then
    printf '\nPanel hazır: https://localhost:8443\n'
    sudo $BIN kurulum-ac 2>/dev/null || true
    exit 0
fi
printf '\nYeni sürüm açılmadı. Hata kaydı:\n'
sudo journalctl -u kutud -n 20 --no-pager || true
if sudo test -x $BIN.eski; then
    echo "Eski sürüme dönülüyor..."
    sudo install -m 755 $BIN.eski $BIN
    sudo systemctl reset-failed kutud || true
    sudo systemctl restart kutud || true
    if up; then printf '\nEski sürüm geri geldi, panel açık.\n'; else printf '\nEski sürüm de açılmadı.\n'; fi
fi
exit 1
