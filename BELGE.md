# Kutu: kurulum, kurtarma, sorun giderme

## Kurulum
1. `go build -o kutud .` ile derleyin ve `sudo sh install.sh` çalıştırın (geliştirme makinesinde `sh deploy.sh`).
2. 15 dakika içinde `/installkutu` adresini açın; parola ve iki adımlı girişi kurun. Süre dolarsa: `sudo kutud kurulum-ac`.
3. Kurtarma kodlarını ve yedek kurtarma anahtarını sunucunun dışında saklayın.
4. Ayarlar'dan dış yedek klasörü tanımlayın.

## WordPress şablonu
Uygulamalar > Hazır şablonlar > WordPress. Site kurulu açılır, kurulum sihirbazı kapalıdır. İlk açılış bir dakika sürebilir;
sorun olursa canlı logda "Kutu:" satırlarına bak. Başlık, e-posta, yönetici parolası ve adres sonradan uygulama penceresinden
değişir (KUTU_WP_…). Port ya da alan adını değiştirirsen KUTU_WP_ADRES'i de değiştir. Kullanıcı adı ve dil sonradan buradan değişmez.
MARIADB_PASSWORD ve WORDPRESS_DB_PASSWORD'ü kurulumdan sonra değiştirme: site veritabanına bağlanamaz.

## Yeni uygulama ve güncelleme
Hangisi olacağını yalnızca yükleme noktası belirler.

**Uygulamalar ekranındaki yükleme alanı her zaman yeni uygulama kurar.** İkinci adımda ad, port ve alan adı sorulur.
Silinmiş bir uygulamanın verisi duruyorsa varsayılan arşivlenip sıfırdan başlanmasıdır.

**Uygulamadaki "Zip ile güncelle" her zaman o uygulamayı günceller** (sürüm yükseltme ya da bozuk kodu onarma).
Ad, dış port, alan adı, RAM, CPU, kopya sayısı, bağlantılar ve mevcut değişken değerleri korunur. Kod, imaj, konteyner
portu ve sağlık kontrolü zip'ten alınır. Bir değişkeni değiştirmek ya da silmek için "Değişkenler" bölümünü kullanın.
Zip'teki ad farklıysa, bir veri klasörü bağlanmayacaksa ayrıca onay istenir. Yedek zip'i güncellemede kullanılmaz;
veriyi onarmak için yedekten geri yükleyin. Servis adı değişirse veri taşınmaz.

Komut satırı: `kutud yukle uyg.zip "" '{"ad":"yeni-ad"}'` ve `kutud guncelle <ad> uyg.zip`.

## Zip indir ve zip'ten kurma
Uygulama kartında "Zip indir". Uygulama kopyalama süresince durur, sonra kendiliğinden açılır. Zip'i yükleme alanına
bırakınca ad, port, alan adı (WordPress'te başlık) sorulur. Kurulum mevcut bir uygulamanın üzerine yazmaz; aynı adlı
silinmiş uygulamanın verisi kalmışsa önce `/var/lib/kutu/eski-veri` altına alınır.
- Zip şifresizdir: bütün verileri ve parolaları içerir.
- Yalnızca `veri` klasörleri girer. Bağlı (`bagli`) uygulamalar ayrıca indirilir.
- Kurarken imajlar internetten çekilir ya da derlenir. Aynı işlemci mimarisi (x64) gerekir.
- Ağa açık ayarı kapalı gelir. WordPress'te port ya da alan adı değişirse veritabanındaki adresler de güncellenir.
- Disk: hazırlarken verinin yaklaşık iki katı boş yer gerekir.

## Güncellemeden sonra
Kaynaklar > Sağlık'taki her ✖ satırını giderin. "Yeniden kur" eski port ve ağ ayarlarını yeniler.
Başka uygulamaya bağlanan varsa: bağlantıyı kaldırın, hedefi yeniden kurun, bağlantıyı geri ekleyin.

## Kurtarma
- Parola ya da telefon kaybı: kurtarma koduyla girin; o da yoksa `sudo kutud sifirla`.
- Sunucu kaybı: yeni makinede kurun, kurulum ekranında "Eski sunucudan dönüyorum" ile dış yedek
  klasörünü ve anahtarı verin, sonra Yedekler > Hepsini geri yükle.
- Bozuk güncelleme: Ayrıntı > Önceki sürüme dön (yalnızca kod) ya da Yedekler > geri yükle (kod ve veri).

## Sorun giderme
- Panel açılmıyor: `sudo journalctl -u kutud -n 50`
- Uygulama açılmıyor: Ayrıntı > Canlı log, ya da `sudo podman ps -a`
- Uygulamaya başka bilgisayardan ulaşılamıyor: Ağ ayarı > Portu ağa aç.
- Derleme durduruldu: sınırlar 1 GB RAM, 20 dakika, 5 GB disk (`derleme.go`).

## Elle yapılacak saldırı denemeleri (hepsi başarısız olmalı)
- `veri: ["/:/host"]` içeren zip yüklemek.
- İkinci bilgisayardan açılmamış bir porta ve izin listesi dışından 8443'e erişmek.
- Bir konteynerden diğer uygulamanın konteyner IP'sine bağlanmak.
- Art arda yanlış parola denemek.

## Kalan riskler
- Kutu güvenmediğiniz kişilerin kodu için tasarlanmadı. Konteynerler ve derlemeler root çalışır.
- Derlemede ağ açıktır. Çalışan konteynerin disk kotası yoktur.
- Dockerfile `FROM` imajları yüklemede özetle sabitlenir; değişkenli ve `--platform` kullanan satırlar ve `COPY --from` imajları sabitlenmez.
- Tarayıcı çerezleri porta göre ayrılmaz; aynı ad üzerindeki başka porttaki uygulama panel çerezini görebilir.
- Alan adı verilen uygulamalar 80/443'te herkese açıktır.
- Dış yedek sunucudan silinebilir. En basit önlem: ara sıra kopyalayıp bağlantısı kesilen ikinci bir disk.
- Ağ yalıtımı, Podman sürümü destekliyorsa ve tüm Kutu ağları yenilendiyse tamdır.

## Parolalar
Adında PASSWORD, PASSWD, SECRET, TOKEN, KEY, CREDENTIAL, DSN, DATABASE_URL geçen ya da _PWD ile
biten değişkenler parola sayılır: `kutu.yaml`'dan çıkarılır ve Podman secret olarak verilir.
Diskte şifrelenmez: `.sirlar.yaml`, `.<uygulama>.ayar.yaml` ve Podman deposu yalnızca root'a açıktır.
Başka adlı değişkenler ve zip'teki diğer dosyalar korunmaz.

## .env
Zip'teki `.env` yüklemede okunur ve koddan silinir; değerler konteynere ortam değişkeni olarak verilir.
Kök `.env` bütün servislere, servis klasöründeki yalnızca o servise gider. `kutu.yaml`'daki dolu değer
ve panelden girilen değer önceliklidir. `.env.production` gibi dosyalar alınmaz, yalnızca uyarılır.
Uygulama dosyanın kendisine muhtaçsa `kutu.yaml`'ın en üstüne `env_dosyasi: kalsin` yazın.
Daha önce kurulan uygulamalarda zip'i yeniden yükleyin; eski imaj ve yedeklerde dosya kalabilir.
Kurulu uygulamalar "Yeniden kur" ile taşınır; eski imaj, sürüm ve yedeklerde parola kalabilir.

## Kaynak ayarı ve disk uyarısı
Ayrıntı > Kaynak ayarı. RAM/işlemci değişince konteynerler yeniden kurulur; açılmazsa eski ayara dönülür.
Disk eşiği sınır değildir, 10 dakikada bir ölçülür. Sunucu diski için %80 uyarısı her zaman açıktır.

## Uygulama penceresi
Uygulama kartına tıkla. Her ayar kendi kutusunda görünür; üzerine tıklayınca yalnızca o ayar değişir.

## Onay düzeyleri
- Uyarı + yeni kod: silme, geri dönüş, geri yükleme, yayına alma, yeniden kurma, imaj güncelleme, zip kurma, root parolası, terminal, görev ekleme/çalıştırma.
- Yeni kod: durdurma.
- Kod (5 dakika geçerli): ağ, kaynak ve değişken ayarları, şablon kurma, yedekten kopya.
- Kodsuz: başlatma, yedekleme, log, doğrulama.

## Veritabanı root parolası
Uygulama penceresindeki kutudan değiştirilir. Eski yedeğe dönülürse parola da o günkü haline döner.

## Gösterge paneli
Ana ekranda ağ hızı (düz çizgi alınan, kesikli gönderilen), işlemci, RAM ve disk yüzdesi ile geçmişi (1 saat - 30 gün). Uygulama adına tıklayınca grafikler o
uygulamayı gösterir; tekrar tıklayınca sisteme döner. Ölçüm 0.42.0 kurulunca birikmeye başlar.
