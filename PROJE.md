# Kutu: proje notları

## Hedef
Zayıf x64 sunucuyu kullanışlı yapan uygulama. Önce mevcut Linux dağıtımlarına kurulur; kendi Alpine tabanlı dağıtımımız sonraki aşama.
Hedeflenen: Debian/Ubuntu, Fedora, Arch, openSUSE, Alpine (systemd veya OpenRC).
Uygulama olarak kurulunca SSH ve disklere dokunmaz; "SSH yok" kuralı yalnızca kendi dağıtımımız içindir.
443 doluysa panel portu ayarlanabilir olmalı. Boşta RAM hedefi < 100 MB.

## İstekler
- Yönetim yalnızca web panelinden: 443 (80 yönlendirir). Son üründe SSH sunucusu yok.
- Tarayıcıda terminal.
- Konteyner oluştur/başlat/durdur; RAM ve CPU sınırı; sanal ortam gibi yalıtım.
- Zip sürükle bırak: kutu.yaml + Dockerfile + kod; ek ayarsız çalışsın.
- Parola zip'te olabilir veya panelden girilir (panel öncelikli).
- Birden fazla servis tek zip'te; adla haberleşme, başlama sırası.
- Sağlık kontrolü ve otomatik yeniden başlatma (elle durdurulan durur; sürekli çökende bekleme artar).
- Kopia yedekleme: zamanlanmış ve her güncellemeden önce; başarısız güncellemede kod+veri geri döner.
- Birden çok konteynerin farklı sürümlerini seçip tek tıkla (kopya olarak) geri yükle; başka sunucuda da.
- Panelden konteyner ağı ve yük dengeleme.

## Kararlar
Go (tek dosya `kutud`), Podman (crun ve Buildah yerine doğrudan), Kopia. btrfs zorunlu değil, varsa hızlı snapshot için kullanılır. Git yok; deploy her seferinde yedek/ içine zip atar.

## Olması gerekenler
Disk/log sınırı ve uyarı, sunucu ayarlarının yedeği, yedek doğrulama, port/alan adı çakışma kontrolü,
zip güvenliği, yalıtılmış derleme, yetkisiz kullanıcıya eşleme, 2 adımlı giriş, işlem kaydı,
ağır işleri sıraya koyma, sistem güncellemesini geri alma, konsoldan parola sıfırlama, saat eşitleme.

## Aşamalar
1. [TAMAM, WSL Ubuntu] Test makinesi ve deploy
2. [TAMAM] Zip yükle, derle, çalıştır, durdur (çoklu servis biçimi dahil)
3. [TAMAM] Log, sağlık, otomatik başlatma
4. [TAMAM] Panel ve terminal
5. [TAMAM] Yedek ve geri dönüş
6. [SÜRÜYOR] Ağ ve yük dengeleme
7. Kendi işletim sistemimiz ve kurulum imajı

## Geliştirme ortamı (varsayım)
Windows + WSL Ubuntu, klasör ~/kutu, `sh deploy.sh`. Sayfa yalnızca https://localhost:8443 (KUTU_ADDR ile değişir).

## Değişiklik günlüğü
- 25.12.2026: 0.1 — durum sayfası, setup.sh, deploy.ps1
- 25.12.2026: 0.2 — dağıtımdan bağımsız uygulama; setup.sh yerine install.sh
- 25.12.2026: 0.3 — komutlar: yukle, baslat, durdur, log, liste; kutu.yaml çoklu servis
- 25.12.2026: 0.4 — kutud gözcüsü: otomatik başlatma, `saglik` yolu, log sınırı 10 MB
- 25.12.2026: 0.5 — panel (parola, HTTPS, sürükle bırak, başlat/durdur/log/sil, konteyner terminali). Sonra: 443, 80 yönlendirme, ana sistem terminali, parolaların panelden girilmesi
- 25.12.2026: 0.6 — aynı adlı yükleme denenir, onay bekler (yayinla/vazgec); önceki sürüme dönüş (yalnızca kod+imaj, veri değil). Eski imaj temizliği yapılacak. Sırada: 5. aşama (Kopia)
- 0.7 — Kopia yedeği (elle, günlük, yayın öncesi), panelden geri yükleme, açılmayan güncellemede kod+veri dönüşü. Depo aynı diskte (/var/lib/kutu/yedekler). Kalan: kopya olarak geri yükleme, başka sunucuya taşıma, dış hedef, silinen uygulamayı panelden geri getirme, eski imaj temizliği. Go ile derlenmeden teslim edildi.
- 0.7 kullanıcı testinden geçti.
- 0.8 — kopya olarak (tekli/çoklu) geri yükleme, silinen uygulamayı yedekten getirme, `disport`, dış hedefe aynalama (`dis-hedef`), başka sunucuda `ice-aktar`, eski imaj temizliği. Go ile derlenmeden teslim edildi. Sırada: 6. aşama (ağ ve yük dengeleme).
- 0.9 — 6. aşama: servis başına `adet` (1-8, veri klasörü olanlar hariç), kutud içinde TCP yük dengeleyici, panelde "ağ ayarı" (kopya sayısı, dış port) ve konteyner IP'si, port çakışma kontrolü. Panel ayarları `.<ad>.ayar.yaml` içinde (güncellemede korunur, henüz yedeğe girmiyor). Go ile derlenmeden teslim edildi. Kalan: alan adına göre yönlendirme, uygulamalar arası ağ.
- 0.10 — alan adına göre HTTP yönlendirme (80, KUTU_WEB ile değişir; `alan`), panel ayarları yedeğe girer. 0.9 kullanıcıda derlendi ve çalıştı. 0.10 derlenmeden teslim edildi. Kalan: alan adları için HTTPS, uygulamalar arası ağ. Not: konteynerler root'a ait, `sudo podman ps`.
- 0.11 — alan adları için HTTPS (443, KUTU_TLS; kendi sertifikan: /var/lib/kutu/sertifika/<alan>.crt/.key, yoksa kendinden imzalı), servis başına `bagli` (diğer uygulamanın ağı; adres: kutu-<uygulama>-<servis>). 0.10 kullanıcı testinden geçti. 0.11 derlenmeden teslim edildi. Kalan: Let's Encrypt (x/crypto/acme vendor'a eklenmeli). Sonra 7. aşama.
- 0.12 — Let's Encrypt (`kutud letsencrypt <e-posta|kapat>`, yalnızca genel alan adları; hata olursa kendinden imzalıya düşer). Derlendi; gerçek Let's Encrypt ile denenmedi. Sırada: 7. aşama (kurulum imajı).
- 0.13 — güvenlik (YOL_HARITASI A): çıkış, 30 dk boşta kapanma, parola değişince oturum düşer, IP başına 5 hatalı deneme / 5 dk, CSP ve güvenlik başlıkları; arayüz app.js ve style.css'e ayrıldı. Sırada: 0.14 (TOTP, işlem kaydı).
- 0.14 — iki adımlı giriş (`kutud 2fa ac|kapat`, yalnızca konsoldan), işlem kaydı (islem.log, panelde). Sırada: 0.15 (konteyner kısıtları).
- 0.15 — konteyner kısıtları: bazı yetkiler kaldırıldı, no-new-privileges, varsayılan 512m RAM ve 512 süreç (`ram`, `surec`, `kisit: gevsek`). Eski konteynerler yeniden kurulunca geçerli olur. Sırada: 0.16 (parola/ortam değişkeni panelden).
- 0.16 — ortam değişkeni/parola panelden (zip'tekinden öncelikli, değer geri gösterilmez, yedeğe girer); kutu.yaml'da boş değer = panelden girilmeli. A bölümü bitti. Sırada: 0.17 (sistem terminali, varsayılan kapalı).
- 0.17 — sistem terminali (root): varsayılan kapalı, `kutud sistem-terminali ac|kapat`, 2FA zorunlu, her açılışta parola+yeni kod, 10 dk tuşsuz kalınca kapanır, işlem kaydına yazılır. Sırada: 0.18 (yeni arayüz).
- 0.18 — yeni arayüz: yan menü, uygulama kartları, renkli durum, mobil uyum, koyu/açık tema. İşlev değişmedi. Go ile derlenmeden ve tarayıcıda denenmeden teslim edildi. Sırada: 0.19 (ayrıntı sayfası, onaylar, bildirimler, canlı derleme çıktısı).
- 0.18 onaylandı.
- 0.19 — uygulama ayrıntı sayfası, onay pencereleri, bildirimler, yükleme ilerlemesi, canlı derleme çıktısı (yanıt sonu \\0OK / \\0HATA). Go ile derlenmeden ve tarayıcıda denenmeden teslim edildi. Sırada: 0.20 (tam ekran sekmeli terminal).

**İlke:** Kurulum ve yönetim panelden yapılır; konsol yalnızca ilk kurulum komutu ve kurtarma içindir. Hassas ayarlar parola + kod ister.
- 0.19.1 — tarayıcıda ilk kurulum (tek kullanımlık bağlantı, QR ile 2FA, dış yedek), Ayarlar sayfası, `sifirla`, install.sh koru/sıfırla sorusu. Go ile derlenmeden teslim edildi. Sırada: 0.20.
- 0.19.2 — dış hedef: * içeren yol reddedilir, yazma denemesi yapılır, yalnızca başarılı aktarımdan sonra kaydedilir; kurulum sayfası yenilenince kod kaybolmaz. Açık: kullanıcının bildirdiği başlatma hatasının nedeni günlük çıktısı olmadan bulunamadı.
- 0.20 — sekmeli terminal, pencereye uyan boyut, tam ekran. Go ile derlenmeden ve tarayıcıda denenmeden teslim edildi. Sırada: 0.21 (CPU, RAM, disk izleme).
- 0.21 — sunucu/konteyner CPU, RAM, disk; %80 disk uyarısı; Terminal sayfası duruma göre yönlendirir (konsol mesajı yok); derlenen uygulamalarda --init. Go ile derlenmeden ve tarayıcıda denenmeden teslim edildi. Sırada: 0.22 (canlı log).
- 0.21.1 — localhost'tan ilk kurulum kod istemez; 2FA uyuşmazlığında saat/eski kayıt teşhisi, yenilemede aynı karekod; konsol yönlendirmeleri kaldırıldı. Kurtarma (parola ve telefon kaybı): `sudo kutud sifirla`. Go ile derlenmeden teslim edildi.
- 0.22 — canlı log, arama, indirme; yerel ve dış depo için ayrı MB sınırı (dış hedef artık ayrı depo); kurulumda onay işaretli adımlar; parola iki kez; 'Konteyneri çoğalt'. Yayın öncesi yedek yalnızca yerelde. Go ile derlenmeden teslim edildi. Sırada: 0.23 (bildirim).
- 0.22.1 — durdurma süresi: verisi olan serviste 120 sn (`kapanma:` ile değişir); zorla durdurma belirgin uyarı verir. Go ile derlenmeden teslim edildi. Açık: bilgisayar/WSL kapanırken konteynerlerin düzgün durdurulması.
- 0.22.1 onaylandı.
- 0.23 — webhook/e-posta bildirimi (çökme, yedek hatası, disk %80), deneme düğmesi. Go ile derlenmeden teslim edildi. Sırada: 0.24 (yedek saati, saklama, doğrulama, kurtarma anahtarı indirme).
- 0.23 bildirimleri çalıştı.
- 0.24 — ayrı Bildirimler sayfası, düzelme ve sistem sağlığı bildirimi, yedek saati ve saklama, haftalık ve elle doğrulama, kurtarma anahtarını indirme, panel ayarları da yedekte. Go ile derlenmeden teslim edildi. Açık: boş makinede geri dönüş denemesi (kullanıcı), kopyaya panel ayarları taşınmaz. Sırada: 0.25.
- 0.25 iptal (güvenlik), temel 0.24. Yeni yol haritası kabul edildi.
- 0.26 — deploy.sh: vet, test, adım mesajları, açılmazsa eski kutud'a dönüş; panelde 'durum – yapılan iş' ve işlem adımları. Go ile derlenmeden teslim edildi. Sırada: 0.27 (zorunlu 2FA, kurtarma kodları).
- 0.26 onaylandı.
- 0.27 — iki adımlı giriş zorunlu, 8 tek kullanımlık kurtarma kodu. Go ile derlenmeden teslim edildi. Sırada: 0.28 (hassas işlemlerde yeniden doğrulama).
- 0.27 sonrası 0.28'e geçildi.
- 0.28 — silme, yayına alma, geri dönüş, geri yükleme, çoğaltma, zip yükleme ve konteyner terminali 5 dk geçerli yeniden doğrulama ister; görünüm yenilendi. Go ile derlenmeden teslim edildi. Sırada: 0.29 (kapanışta düzgün durdurma).
- 0.29 — systemd ile kapanışta sıralı durdurma, panelde 'Güvenle durdur'. WSL'nin ani kapanışında (wsl --shutdown, Windows kapanışı) garanti yok. Go ile derlenmeden ve gerçek kapanışta denenmeden teslim edildi. Sırada: 0.30 (yayın öncesi yedek dış hedefe).
- 0.29 denemesinde konteynerler zorla kapandı (python PID 1, başlatıcı yok).
- 0.30 — 'Yeniden kur', catatonit denetimi; yayın öncesi yedek dış hedefe de; dış disk uyarısı. Go ile derlenmeden teslim edildi. Sırada: 0.31 (veritabanı dökümü).
- 0.31 — `dokum: postgres|mariadb` ile elle/günlük yedek durdurmadan; geri yükleme ve çoğaltmada döküm yüklenir. ornek-db.zip. Go ile derlenmeden ve gerçek veritabanıyla denenmeden teslim edildi. Sırada: 0.32 (boş makineye kurtarma sihirbazı).
- 0.31 onaylandı.
- 0.32 — kurulumda eski yedekten dönüş, 'Hepsini geri yükle'. 0.33 — nginx, PostgreSQL, MariaDB şablonları. Go ile derlenmeden teslim edildi. Sırada: 0.34 (zamanlanmış görevler).
- 0.33 sonrası 0.34'e geçildi.
- 0.34 — konteyner içinde zamanlanmış görevler; çıktı panelde, hata bildirilir. Görevler yedeğe girmez. Go ile derlenmeden teslim edildi. Sırada: 0.35 (imzalı paketle panelden güncelleme).
- 0.35 (panelden güncelleme) ertelendi: risk kazancından büyük.
- 0.36 — ağa açma ayarı, izinli IP listesi, panel alan adı (443), ağdan sistem terminali ayrıca kapalı, sertifika parmak izi. WSL NAT modunda kaynak IP görünmez. Go ile derlenmeden teslim edildi; başka bilgisayardan denenmedi.
- 0.36.1 — güvenlik: veri yolu denetimi (sunucu klasörü bağlanamaz), ad çakışması engeli, ağ ayarı ve değişkenler yeniden doğrulama ister. Go ile derlenmeden ve denenmeden teslim edildi.
- 0.37.1 — onaylı izinler: her yüklemede derlemeden önce izin listesi gösterilir ve onay istenir (komut satırı: kutud yukle <zip> <onay>). Go ile derlenmeden ve denenmeden teslim edildi.
- 0.37.2 — port ve ağ yalıtımı: portlar varsayılan 127.0.0.1'de, ağa açma panelde 'Ağ ayarı'; uygulama ağları isolate=true. Mevcut uygulamalarda 'Yeniden kur' gerekir. Go ile derlenmeden ve denenmeden teslim edildi.
- 0.37.3 — derleme sınırları: 1 GB RAM, 20 dk, 5 GB disk. Çalışan konteynerin disk kotası ve derlemede ağ kısıtı yok. Go ile derlenmeden ve denenmeden teslim edildi.
- 0.37.5 — hazır imajlar (imaj:) özetle sabitlenir; güncelleme ve geri yükleme aynı özeti kullanır. Dockerfile FROM ve panelde güncelleme bildirimi yok. Go ile derlenmeden ve denenmeden teslim edildi.
- 0.37.6 — zamanlanmış görevler yedeğe girer, ayar çift kopyalanmaz; install.sh kutud'u ve kapanış birimini kurar. Silinemez dış hedef yapılmadı. Go ile derlenmeden ve denenmeden teslim edildi.
- 0.37.7 — sağlık tablosu (Sistem sayfası): araçlar, disk, yedek, ağ yalıtımı, açık port, başlatıcı; çözüm düğmeleri. Go ile derlenmeden ve denenmeden teslim edildi.
- 0.38.0 — hazır imajlar için onaylı güncelleme, saldırı testleri, BELGE.md. Go ile derlenmeden ve denenmeden teslim edildi.
- 0.38.1 — parolalar kutu.yaml'dan ayrıldı, konteynere Podman secret ile verilir; döküm ve görevlerde de erişilir. Go ile derlenmeden ve denenmeden teslim edildi.
- 0.39.0 — panelden RAM/işlemci ayarı, konteyner başına disk uyarı eşiği, veritabanı tablolarını görüntüleme ve satır ekleme. Go ile derlenmeden ve denenmeden teslim edildi.
- 0.40.0 — veritabanı ekranı kaldırıldı; uygulama penceresi yenilendi (ayarlar görünür, tıklayıp değiştirilir), duruma göre Başlat/Durdur. Go ile derlenmeden ve denenmeden teslim edildi.
- 0.41.0 — onay düzeyleri, veritabanı root parolasını güvenli değiştirme, kopyalar tek servis olarak gösterilir. Go ile derlenmeden ve denenmeden teslim edildi.
- 0.42.0 — ana ekranda gösterge paneli: sistem ve uygulama başına kaynak kullanımı, 30 güne kadar geçmiş. Go ile derlenmeden ve denenmeden teslim edildi.
- 0.43.0 — gösterge paneline ağ trafiği grafiği (sistem ve uygulama başına). Go ile derlenmeden ve denenmeden teslim edildi.
- 0.44.0 — inceleme ve sağlamlaştırma: çift test adı (go vet dağıtımı durduruyordu); başarısız "Önceki sürüme dön" sağlam sürümü siliyordu; yarım kalan geri yükleme artık eski hale döner; yedek içe aktarma anahtarı önce doğrular ve eski depoyu silmez; panel yenilemesi bağlantı kopunca durmaz; install.sh güncellemede servisi yeniden başlatır; eski deploy.ps1 kaldırıldı. Go ile derlenmeden teslim edildi.

- 0.45.0 — zip'teki .env içeri alınıp koddan siliniyor; yarım kalan işlerin geçici dosyaları temizleniyor; Kutu'nun sertifikaları bitimine 30 gün kala yenileniyor. Go ile derlenmeden teslim edildi.
- 0.46.0 — hazır şablonlara WordPress (WordPress + MariaDB): ayarlar ve parolalar panelden girilir, kurulum sihirbazı kapalıdır, site kurulu açılır. Go ile derlenmeden ve denenmeden teslim edildi.
- 0.47.0 — "Zip indir": kod, parolalar, ayarlar, görevler ve veri birimleriyle anlık yedek; yüklenince ad, port, alan adı ve WordPress başlığı seçilerek kurulur. İşlem kaydına parola ve gizli anahtar yazılması düzeltildi, eski kayıtlar açılışta temizlenir. Go ile derlenmeden ve denenmeden teslim edildi.
- 0.49.0 — yeni kurulum ve güncelleme yükleme noktasıyla ayrıldı; güncellemede kurulu ayarlar korunur; veri birimleri klasör yoluna bağlandı; veri uyarısı ve sürüm farkı onayda gösterilir. Go ile derlendi ve testler geçti; gerçek Podman ve tarayıcıda denenmedi.
- 0.50.0 — her işlem konsola adım sonuçlarını ve son durumu (✓, ✗, ⚠) yazar; silme önce kapatıp sonra siler ve görevleri ancak bundan sonra kaldırır. Go ile derlendi, testler geçti; gerçek Podman ve tarayıcıda denenmedi.
- 0.51.0 — yeni görünüm; sunucu CPU/RAM uyarısı; Dockerfile FROM imajları yüklemede sabitlenir. Go ile derlenmeden ve denenmeden teslim edildi.
- 0.52.0 — logo ve sekme ikonu. Go ile derlenmeden ve denenmeden teslim edildi.
- 0.53.0 — açılış sayfası Kaynaklar; Uygulamalar, İşlem kayıtları, Bildirimler (son bildirimler) ve gruplu Ayarlar yeniden düzenlendi. Go ile derlenmeden ve tarayıcıda denenmeden teslim edildi.
- 0.54.0 — 15 arayüz dili (ana metinler), kurulumda ve Ayarlar > Genel’de dil seçimi, Arapça için sağdan sola. Go ile derlenmeden ve tarayıcıda denenmeden teslim edildi.
- 0.55–0.56 — panel metinleri ve durum/ilerleme mesajlarının İngilizcesi; diğer dillerde yedek dil. Hata mesajları ve bildirimler Türkçe kaldı. Go ile derlenmeden ve tarayıcıda denenmeden teslim edildi.
- 0.57.0 — sunucu hata, sağlık ve izin metinlerinin İngilizcesi (panelde). Diğer 13 dil yedek olarak İngilizce gösterir. Go ile derlenmeden ve tarayıcıda denenmeden teslim edildi.
- 0.58.0 — ilk kurulum /installkutu adresinde, 15 dakikalık pencereyle ve kodsuz; kurulumdan sonra sayfa 404 döner. Tek kullanımlık kurulum kodu kaldırıldı.
