<p align="center"><img src="logo.svg" width="96" alt="Kutu logo"></p>

# Kutu

[English](README.md) | **Türkçe**

Zayıf x64 sunucuları kullanışlı hale getiren, web panelinden yönetilen konteyner platformu. Zip dosyasını panele sürükleyip bırakın; Kutu derlesin, çalıştırsın, izlesin ve yedeklesin.

Go ile yazılmıştır, konteynerler için **Podman**, yedekler için **Kopia** kullanır.


## İçindekiler

- [Özellikler](#özellikler)
- [Gereksinimler](#gereksinimler)
- [Kurulum](#kurulum)
- [İlk yapılandırma](#ilk-yapılandırma)
- [İlk uygulama](#i̇lk-uygulama)
- [kutu.yaml başvurusu](#kutuyaml-başvurusu)
- [Parolalar ve ortam değişkenleri](#parolalar-ve-ortam-değişkenleri)
- [Hazır şablonlar](#hazır-şablonlar)
- [Güncelleme](#güncelleme)
- [Yedekleme ve geri yükleme](#yedekleme-ve-geri-yükleme)
- [Ağ ve alan adları](#ağ-ve-alan-adları)
- [Güvenlik](#güvenlik)
- [Komut satırı](#komut-satırı)
- [Sorun giderme](#sorun-giderme)
- [Bilinen sınırlar](#bilinen-sınırlar)
- [Geliştirme](#geliştirme)

## Özellikler

**Uygulama yönetimi**
- Zip ile kurulum: `kutu.yaml`, `Dockerfile` ve kod
- Tek zip içinde birden fazla servis
- Sağlık kontrolü ve otomatik yeniden başlatma
- RAM, CPU ve süreç sınırları
- Güncellemeden önce onay; önceki sürüme dönüş
- Konteyner içinde zamanlanmış görevler

**Panel**
- Canlı derleme çıktısı ve canlı log (arama, indirme)
- Tarayıcıda sekmeli, tam ekran terminal
- CPU, RAM, disk ve ağ grafikleri (30 güne kadar)
- Webhook ve e-posta bildirimleri
- 16 arayüz dili, açık/koyu tema, mobil uyum

**Veri güvenliği**
- Elle, günlük ve yayın öncesi Kopia yedekleri
- Dış klasöre yedek aktarımı ve yedek doğrulama
- PostgreSQL ve MariaDB için durdurmadan döküm
- Uygulamayı tek zip olarak indirip başka sunucuya kurma

**Ağ**
- Servis başına 1–8 kopya ve TCP yük dengeleme
- Alan adına göre yönlendirme, HTTPS ve Let's Encrypt
- Portlar varsayılan olarak yalnızca yerel adreste açık

## Gereksinimler

| Gereksinim | Açıklama |
|---|---|
| İşlemci | x64 |
| Dağıtım | Debian/Ubuntu, Fedora, Arch, openSUSE veya Alpine hedeflenir |
| Servis yöneticisi | systemd veya OpenRC |
| Yetki | root |
| Derleme | Go 1.22 veya üzeri (bağımlılıklar `vendor/` içinde) |
| Araçlar | Podman (betik kurar), Kopia |

**Kopia** yalnızca Debian/Ubuntu'da otomatik kurulur. Diğer dağıtımlarda [kopia.io](https://kopia.io) üzerinden elle kurun; aksi halde yedekleme ve güncelleme çalışmaz.

Geliştirme Windows üzerinde WSL Ubuntu ile yapılmaktadır. Diğer dağıtımlar hedeflenir, ancak denendikleri doğrulanmamıştır.

## Kurulum

```sh
git clone https://github.com/onurelmas/kutu.git
cd kutu
sudo apt update && sudo apt install -y golang-go
go build -o kutud .
sudo sh install.sh
sh deploy.sh
```

`install.sh` Podman'ı kurar, `kutud` dosyasını `/usr/local/bin` altına kopyalar ve servisi başlatır. SSH ayarlarına ve disklere dokunmaz.

Betik kurulu bir sistemde yeniden çalıştırılırsa ayarları korumayı ya da sıfırlamayı sorar. Sıfırlama uygulamaları ve yedekleri silmez.

## İlk yapılandırma

Panel henüz kurulmadıysa `install.sh` kurulum sayfasını **15 dakika** açar.

1. `https://alanadiniz/installkutu` adresini açın (sunucuda: `https://localhost:8443/installkutu`). Kendinden imzalı sertifikada tarayıcı uyarı verir.
2. Arayüz dilini seçin ve panel parolasını belirleyin (en az 8 karakter).
3. Karekodu bir doğrulama uygulamasıyla okutun. İki adımlı giriş zorunludur.
4. **Kurtarma kodlarını** ve **yedek kurtarma anahtarını** sunucunun dışında saklayın.
5. Ayarlar'dan bir dış yedek klasörü tanımlayın.

Kurulumdan sonra `/installkutu` 404 döner, giriş ana adresten yapılır. 15 dakika dolarsa `install.sh`'i yeniden çalıştırın ya da `sudo kutud kurulum-ac` yazın.

> **Uyarı:** pencere açıkken **sayfaya ilk ulaşan kişi panelin, dolayısıyla sunucunun sahibi olur.** Kurulumu hemen tamamlayın. Yeni bir kurulum "zaten kurulu" diyorsa ve bunu siz yapmadıysanız hiçbir şey yüklemeyin: sunucuyu yeniden kurun ya da en azından `sudo kutud sifirla` çalıştırın.

Panel varsayılan olarak yalnızca `https://localhost:8443` adresinde dinler. Kurulumdan önce alan adı kullanmak için önüne ters proxy koyun ve `Host` başlığını olduğu gibi iletin (nginx):

```nginx
location / {
    proxy_pass https://127.0.0.1:8443;
    proxy_set_header Host $host;
    proxy_http_version 1.1;
    proxy_set_header Upgrade $http_upgrade;
    proxy_set_header Connection "upgrade";
}
```

Ters proxy arkasında panel herkesi `127.0.0.1` olarak görür: izinli IP listesi işlemez ve hatalı giriş sınırı herkes için ortaktır. Alan adı yoksa SSH tüneli kullanabilirsiniz: `ssh -L 8443:localhost:8443 kullanici@sunucu`.

## İlk uygulama

Depodaki `ornek.zip` küçük bir web sayfası sunar. Yapısı:

```
ornek.zip
├── kutu.yaml
├── Dockerfile
└── index.html
```

`kutu.yaml`:

```yaml
ad: merhaba
servisler:
  - ad: web
    port: 8000
    ram: 128m
    cpu: 0.5
    saglik: /
```

`Dockerfile`:

```dockerfile
FROM docker.io/library/python:3-alpine
WORKDIR /app
COPY index.html .
CMD ["python", "-m", "http.server", "8000"]
```

Zip'i **Uygulamalar** ekranına bırakın, ad ve portu seçin, izin listesini inceleyip onaylayın.

## kutu.yaml başvurusu

Üst düzey alanlar:

| Alan | Açıklama |
|---|---|
| `ad` | Uygulama adı: küçük harf, rakam ve tire; en çok 31 karakter |
| `servisler` | Servis listesi |
| `env_dosyasi` | `kalsin` yazılırsa `.env` dosyası koddan silinmez |

Servis alanları:

| Alan | Açıklama |
|---|---|
| `ad` | Servis adı; aynı kurallar geçerlidir |
| `imaj` | Hazır imaj. Boşsa `Dockerfile` derlenir |
| `dizin` | `Dockerfile` klasörü (zip içinde) |
| `port` | Konteynerin dinlediği port |
| `disport` | Sunucuda açılacak port. Boşsa `port` kullanılır; 8443 panele ayrılmıştır |
| `ram` | RAM sınırı, ör. `256m` (varsayılan 512m) |
| `cpu` | CPU sınırı, ör. `0.5` |
| `surec` | En fazla süreç sayısı (varsayılan 512) |
| `veri` | Kalıcı veri klasörleri (konteyner içindeki tam yol) |
| `env` | Ortam değişkenleri. Boş değer, panelden girilmesi gerektiğini belirtir |
| `saglik` | Sağlık kontrolü yolu, ör. `/` |
| `kapanma` | Durdururken beklenecek süre (saniye) |
| `dokum` | `postgres` veya `mariadb`; veri klasörü gerektirir |
| `adet` | Kopya sayısı (en çok 8). Veri klasörü olan servis çoğaltılamaz |
| `alan` | 80/443 üzerinden yayınlanacak alan adı |
| `bagli` | Ağına bağlanılacak diğer uygulamalar |
| `kisit` | `gevsek` yazılırsa güvenlik kısıtları kaldırılır (önerilmez) |

### Çok servisli örnek

```yaml
ad: notlar
servisler:
  - ad: db
    imaj: docker.io/library/postgres:17-alpine
    veri: [/var/lib/postgresql/data]
    env:
      POSTGRES_PASSWORD: ""
    dokum: postgres
  - ad: web
    dizin: web
    port: 8000
    disport: 8100
    saglik: /
    env:
      POSTGRES_PASSWORD: ""
```

Servisler listedeki sırayla başlatılır ve ters sırayla durdurulur. Aynı uygulamadaki servisler birbirine servis adıyla erişir (`db:5432`). `bagli` ile bağlanılan başka bir uygulamanın adresi `kutu-<uygulama>-<servis>` biçimindedir.

Zip açıldığında en fazla 500 MB olabilir.

## Parolalar ve ortam değişkenleri

- Adında `PASSWORD`, `PASSWD`, `SECRET`, `TOKEN`, `KEY`, `CREDENTIAL`, `DSN` veya `DATABASE_URL` geçen ya da `_PWD` ile biten değişkenler parola sayılır. Bunlar `kutu.yaml`'dan çıkarılır ve Podman secret olarak verilir.
- Zip içindeki `.env` yükleme sırasında okunur ve koddan silinir. Kökteki `.env` tüm servislere, servis klasöründeki yalnızca o servise gider.
- Panelden girilen değer ve `kutu.yaml`'daki dolu değer `.env` dosyasından önceliklidir.
- `.env.production` gibi dosyalar alınmaz, yalnızca uyarı verilir.
- Parolalar diskte **şifrelenmez**; ilgili dosyalara yalnızca root erişebilir.

## Hazır şablonlar

**Uygulamalar > Hazır şablonlar** altında: **nginx**, **PostgreSQL**, **MariaDB** ve **WordPress**.

WordPress, MariaDB ile birlikte kurulu olarak açılır; kurulum sihirbazı kapalıdır. İlk açılış bir dakika sürebilir. `MARIADB_PASSWORD` ve `WORDPRESS_DB_PASSWORD` değerlerini kurulumdan sonra değiştirmeyin, aksi halde site veritabanına bağlanamaz.

## Güncelleme

- **Uygulamalar** ekranındaki yükleme alanı her zaman **yeni** uygulama kurar.
- Uygulamadaki **Zip ile güncelle** o uygulamayı günceller.

Güncellemede ad, dış port, alan adı, kaynak sınırları, kopya sayısı, bağlantılar ve değişken değerleri korunur. Kod, imaj, konteyner portu ve sağlık kontrolü zip'ten alınır. Servis adı değişirse o servisin verisi taşınmaz.

Açılmayan bir güncellemede kod ve veri önceki haline döndürülür. Panelden **Önceki sürüme dön** yalnızca kodu geri alır.

Kutu'nun kendisini güncellemek için:

```sh
git pull
go build -o kutud .
sudo sh install.sh
```

Güncellemeden sonra **Kaynaklar > Sağlık** ekranındaki sorunlu satırları giderin.

## Yedekleme ve geri yükleme

- Yedekler elle, günlük ve her yayın öncesinde alınır.
- Yerel depo `/var/lib/kutu/yedekler` altındadır. Aynı diskte olduğu için mutlaka bir **dış yedek** tanımlayın.
- Geri yükleme kod ve veriyi birlikte döndürür. Bir yedekten ayrı bir kopya da açılabilir.

**Sunucu kaybı durumunda:** Yeni makineye Kutu'yu kurun, kurulum ekranında **Eski sunucudan dönüyorum** seçeneğiyle dış yedek klasörünü ve kurtarma anahtarını girin, sonra **Yedekler > Hepsini geri yükle** düğmesini kullanın.

**Zip indir:** Uygulama kopyalama süresince durur, sonra yeniden açılır. İndirilen zip başka bir x64 sunucuya kurulabilir.

> ⚠️ İndirilen zip **şifresizdir** ve tüm verileri ve parolaları içerir. Bağlı uygulamalar ayrıca indirilmelidir.


## Sunucu klasörlerine yazma izni

Uygulama ayarlarından host klasörü `ro` veya `rw` olarak bağlanabilir. `rw` için **Yazma izni ver** seçildiğinde KUTU, uygulamanın kullandığı UID'lere POSIX ACL ekler.

- Görünür normal dosya ve dizinlerde uygulama UID'sine yazma ACL'si verilir. Gizli normal dosya/dizinlere (`.env`, `.git`, `.ssh` vb.) uygulama UID'si için açık `---` ACL girdisi eklenir; böylece normal modun (`0644` gibi) sağladığı okuma erişimi de engellenir. Aynı inode'un görünür hard link adları da engellenir.
- Önceden var olan aynı UID ACL girdisi ve dosyanın sahibi olan UID'nin `user::` izinleri üzerine yazılmaz. Bu istisnalarda KUTU mevcut izinleri korur; dolayısıyla önceden verilmiş bir ACL, gizli dosyanın erişilebilir kalmasına neden olabilir.
- Sembolik bağlara ve özel dosyalara ACL uygulanmaz. Bunları doğrudan içeren dizin yalnızca kendisi için `r-x` alır; üst dizin ağacının tamamı kilitlenmez. Görünür normal dosyalar ayrı ACL'leriyle düzenlenebilir.
- KUTU varsayılan ACL eklemez. Uygulama kendi oluşturduğu dosyalara yazabilir; host üzerinden sonradan oluşturulan/değiştirilen dosyalar için klasör ayarını **Yazma izni ver** seçili olarak yeniden uygulayın.
- KUTU eklediği ACL kayıtlarını inode kimliğiyle takip eder; uygulamanın servis veya klasör bağlantısı kaldırılırken yalnızca KUTU'nun yönettiği izinleri geri alır. Aynı izni kullanan başka bir servis varsa son referans kaldırılana kadar korur.

> **KUTU-4'ten yükseltme:** Önceki sürümün eklediği ACL'ler yeni kayıt defterine otomatik aktarılamaz. Daha önce RW bağlanmış klasörleri `getfacl -R` ile inceleyin. `setfacl -b` kullanmayın; yöneticinin kendi ACL kayıtlarını da silebilir.

## Ağ ve alan adları

| Hizmet | Varsayılan | Değiştiren ortam değişkeni |
|---|---|---|
| Panel | `127.0.0.1:8443` | `KUTU_ADDR` |
| Alan adı HTTP | `:80` | `KUTU_WEB` |
| Alan adı HTTPS | `:443` | `KUTU_TLS` |

- Uygulama portları varsayılan olarak `127.0.0.1` üzerinde açılır. Ağa açmak için uygulamanın **Ağ ayarı** bölümünü kullanın.
- `alan` tanımlanan uygulamalar 80/443 üzerinde **herkese açıktır**.
- Kendi sertifikanız: `/var/lib/kutu/sertifika/<alan>.crt` ve `.key`.
- Let's Encrypt: `sudo kutud letsencrypt eposta@ornek.com` (kapatmak için `kapat`). Yalnızca genel alan adlarında çalışır.

## Güvenlik

- Zorunlu iki adımlı giriş ve 8 tek kullanımlık kurtarma kodu
- Hatalı giriş denemesi sınırı ve boşta oturum kapatma
- Hassas işlemlerde yeniden doğrulama
- Yüklemeden önce izin listesi ve onay
- Kısıtlı konteyner yetkileri ve `no-new-privileges`
- Derleme sınırları: 1 GB RAM, 20 dakika, 5 GB disk
- İşlem kaydı
- Sunucu (root) terminali varsayılan olarak kapalı

> **Önemli:** Kutu, güvenmediğiniz kişilerin kodunu çalıştırmak için tasarlanmadı. Konteynerler ve derlemeler root olarak çalışır.

## Komut satırı

Yönetim panelden yapılacak şekilde tasarlanmıştır. Konsol ilk kurulum ve kurtarma içindir. Komutları `sudo` ile çalıştırın.

| Komut | İşlev |
|---|---|
| `kutud kurulum-ac` | Kurulum sayfasını 15 dakika açar |
| `kutud sifirla` | Panel ayarlarını sıfırlar; uygulamalar ve yedekler kalır |
| `kutud parola` | Panel parolasını değiştirir |
| `kutud liste` | Konteynerleri listeler |
| `kutud yukle <zip>` | Zip'ten uygulama yükler; izinleri onaylamanız istenir |
| `kutud guncelle <ad> <zip>` | Uygulamayı günceller |
| `kutud baslat <ad>` / `durdur <ad>` | Başlatır veya durdurur |
| `kutud log <ad>` | Son log satırlarını gösterir |
| `kutud sil <ad>` | Uygulamayı siler |
| `kutud yedekle <ad>` | Yedek alır |
| `kutud yedekler <ad>` | Yedekleri listeler |
| `kutud geri-yukle <ad> <yedek-no>` | Yedeği geri yükler |
| `kutud dis-hedef <klasör>` | Dış yedek klasörünü ayarlar |
| `kutud anahtar` | Yedek kurtarma anahtarını yazdırır |
| `kutud dogrula` | Yedekleri doğrular |
| `kutud kapat` / `ac` | Tüm uygulamaları durdurur veya başlatır |
| `kutud sistem-terminali ac\|kapat` | Sunucu terminalini açar veya kapatır |

## Sorun giderme

| Sorun | Çözüm |
|---|---|
| Panel açılmıyor | `sudo journalctl -u kutud -n 50` |
| Uygulama açılmıyor | Ayrıntı > Canlı log ya da `sudo podman ps -a` |
| Başka bilgisayardan erişilemiyor | Ağ ayarı > Portu ağa aç |
| Derleme durduruldu | Derleme sınırlarını aşmış olabilir |
| Parola veya telefon kayboldu | Kurtarma koduyla girin; o da yoksa `sudo kutud sifirla` |

## Bilinen sınırlar

- Derleme sırasında ağ açıktır.
- Çalışan konteynerler için disk kotası yoktur; disk eşiği yalnızca uyarı verir.
- Değişkenli veya `--platform` kullanan `FROM` satırları ve `COPY --from` imajları özetle sabitlenmez.
- Tarayıcı çerezleri porta göre ayrılmaz; aynı adresteki başka bir porttaki uygulama panel çerezini görebilir.
- Dış yedek sunucudan silinebilir. Ara sıra bağlantısı kesilen ikinci bir diske kopya alın.
- Ağ yalıtımı, kurulu Podman sürümünün desteğine bağlıdır.
- WSL'nin ani kapanışında konteynerlerin düzgün durdurulması garanti değildir.
- Arayüzde bazı mesajlar Türkçe dışındaki dillerde İngilizce görünür.

## Geliştirme

```sh
go vet ./...
go test ./...
sh deploy.sh
```

`deploy.sh` kodu denetler, test eder, derler ve servisi yeniden başlatır. Panel açılmazsa önceki sürüme döner. systemd gerektirir.

| Yol | İçerik |
|---|---|
| `*.go` | Sunucu kodu |
| `web/` | Panel arayüzü; çeviriler `web/i18n.js` içinde |
| `sablon/` | WordPress ve taşıma şablonları |
| `BELGE.md` | Kurtarma ve sorun giderme notları |
| `PROJE.md` | Proje notları ve değişiklik günlüğü |

Kaynak kodda komut, ayar ve dosya adları Türkçedir.
