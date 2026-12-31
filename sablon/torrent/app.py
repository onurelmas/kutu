import hmac, json, os, secrets, shutil, signal, threading, time, zipfile
from http.server import ThreadingHTTPServer, BaseHTTPRequestHandler
from urllib.parse import urlsplit, parse_qs, quote
from http.cookies import SimpleCookie
import libtorrent as lt

DATA = os.environ.get("DATA", "/data")
DOWN, STATE = DATA + "/indirilenler", DATA + "/durum"
os.makedirs(DOWN, exist_ok=True)
os.makedirs(STATE, exist_ok=True)

def read(name, default):
    try:
        with open(f"{STATE}/{name}") as f:
            return f.read().strip() or default
    except FileNotFoundError:
        return default

def account():
    return read("kullanici", "torrent"), os.environ.get("PANEL_PASSWORD") or read("parola", "torrent")

if not os.path.exists(STATE + "/anahtar"):
    with open(STATE + "/anahtar", "w") as f:
        f.write(secrets.token_hex(32))

def token():
    return hmac.new(read("anahtar", "").encode(), "\0".join(account()).encode(), "sha256").hexdigest()

ses = lt.session({"listen_interfaces": "0.0.0.0:6881",
                  "dht_bootstrap_nodes": "dht.libtorrent.org:25401,router.bittorrent.com:6881,router.utorrent.com:6881,dht.transmissionbt.com:6881",
                  "announce_to_all_trackers": True, "announce_to_all_tiers": True,
                  "alert_mask": lt.alert.category_t.storage_notification | lt.alert.category_t.error_notification})
errors = {}  # torrent -> son izleyici hatası
lock = threading.RLock()
stop = threading.Event()

# Sunucudan yanıt verdiği doğrulanan izleyiciler
EXTRA = ["udp://open.stealth.si:80/announce", "udp://tracker.torrent.eu.org:451/announce"]

def extra(h):
    ti = h.torrent_file()
    if not (ti and ti.priv()):  # özel torrentlere izleyici eklenmez
        for url in EXTRA:
            h.add_tracker({"url": url})

def add(atp):
    atp.save_path = DOWN
    h = ses.add_torrent(atp)
    extra(h)
    h.save_resume_data(lt.save_resume_flags_t.save_info_dict)
    return h

for n in os.listdir(STATE):
    if n.endswith(".resume"):
        try:
            with open(f"{STATE}/{n}", "rb") as f:
                extra(ses.add_torrent(lt.read_resume_data(f.read())))
        except Exception as e:
            print("Yüklenemedi:", n, e)

def torrents():
    return {str(h.info_hash()): h for h in ses.get_torrents()}

def write_alerts():
    for a in ses.pop_alerts():
        if isinstance(a, lt.tracker_error_alert):
            errors[str(a.handle.info_hash())] = a.message()
            print("İzleyici:", a.message())
        elif isinstance(a, lt.listen_failed_alert):
            print("Dinleme:", a.message())
        if isinstance(a, lt.save_resume_data_alert):
            key = str(a.handle.info_hash())
            if key in torrents():
                with open(f"{STATE}/{key}.tmp", "wb") as f:
                    f.write(lt.write_resume_data_buf(a.params))
                os.replace(f"{STATE}/{key}.tmp", f"{STATE}/{key}.resume")

def worker():
    tick = 0
    while not stop.wait(1):
        with lock:
            tick += 1
            for key, h in torrents().items():
                mark = f"{STATE}/{key}.bitti"
                s = h.status()
                # İndirme bitince paylaşımı durdur (bir kez; "Devam" ile yeniden açılır)
                if s.has_metadata and s.is_seeding and not os.path.exists(mark):
                    h.unset_flags(lt.torrent_flags.auto_managed)
                    h.pause()
                    open(mark, "w").close()
                    h.save_resume_data(lt.save_resume_flags_t.save_info_dict)
                elif tick % 30 == 0:
                    h.save_resume_data(lt.save_resume_flags_t.save_info_dict)
            write_alerts()

def files(h):
    ti = h.torrent_file()
    if not ti:
        return []
    fs, done = ti.files(), h.file_progress()
    return [(i, fs.file_path(i), fs.file_size(i), done[i]) for i in range(fs.num_files())
            if not fs.file_flags(i) & lt.file_storage.flag_pad_file]

def listing():
    out = []
    for key, h in torrents().items():
        s = h.status()
        out.append({"id": key, "ad": s.name or key, "yuzde": round(s.progress * 100, 1),
                    "hiz": s.download_rate, "es": s.num_peers, "izleyici": errors.get(key, ""),
                    "durdu": bool(s.flags & lt.torrent_flags.paused),
                    "hata": s.errc.message() if s.errc.value() else "",
                    "dosyalar": [{"i": i, "yol": p, "boyut": n, "hazir": d >= n} for i, p, n, d in files(h)]})
    return {"dht": ses.status().dht_nodes, "bos": shutil.disk_usage(DOWN).free, "liste": out}

def safe(rel):
    root = os.path.realpath(DOWN)
    p = os.path.realpath(os.path.join(root, rel))
    if not p.startswith(root + os.sep):
        raise ValueError("geçersiz yol")
    return p

class Handler(BaseHTTPRequestHandler):
    timeout = 120

    def log_message(self, *a):
        pass

    def reply(self, code, body=b"", kind="text/plain; charset=utf-8", extra={}):
        self.send_response(code)
        for k, v in {"Content-Type": kind, "Content-Length": str(len(body)),
                     "X-Content-Type-Options": "nosniff", **extra}.items():
            self.send_header(k, v)
        self.end_headers()
        self.wfile.write(body)

    def allowed(self):
        c = SimpleCookie(self.headers.get("Cookie", "")).get("torrent_oturum")
        return bool(c) and hmac.compare_digest(c.value.encode(), token().encode())

    def session(self):
        self.reply(200, b"ok", extra={"Set-Cookie": f"torrent_oturum={token()}; Path=/; HttpOnly; SameSite=Strict; Max-Age=2592000"})

    def attach(self, name):
        return "attachment; filename*=UTF-8''" + quote(name)

    def do_GET(self):
        u = urlsplit(self.path)
        q = {k: v[0] for k, v in parse_qs(u.query).items()}
        if u.path == "/saglik":
            return self.reply(200, b"ok")
        if u.path == "/":
            with open("index.html", "rb") as f:
                return self.reply(200, f.read(), "text/html; charset=utf-8")
        if u.path == "/api/bilgi":
            return self.reply(200, json.dumps({"varsayilan": account() == ("torrent", "torrent")}).encode(), "application/json")
        if not self.allowed():
            return self.reply(401)
        if u.path == "/api/liste":
            with lock:
                data = listing()
            return self.reply(200, json.dumps(data).encode(), "application/json")
        with lock:
            h = torrents().get(q.get("id"))
            fl = files(h) if h else []
            name = h.status().name if h else ""
        try:
            if u.path == "/indir":
                i, rel, size, done = next(f for f in fl if str(f[0]) == q.get("i"))
                if done >= size:
                    return self.send_file(safe(rel))
            if u.path == "/zip" and fl and all(d >= n for _, _, n, d in fl):
                return self.send_zip(name, [(safe(p), p) for _, p, _, _ in fl])
        except (StopIteration, ValueError, FileNotFoundError):
            pass
        self.reply(404, "Dosya hazır değil".encode())

    def send_file(self, path):
        with open(path, "rb") as f:
            size = os.fstat(f.fileno()).st_size
            start, code = 0, 200
            r = self.headers.get("Range", "")
            if r.startswith("bytes=") and r.endswith("-") and r[6:-1].isdigit() and int(r[6:-1]) < size:
                start, code = int(r[6:-1]), 206
            self.send_response(code)
            self.send_header("Content-Type", "application/octet-stream")
            self.send_header("Content-Disposition", self.attach(os.path.basename(path)))
            self.send_header("Content-Length", str(size - start))
            self.send_header("Accept-Ranges", "bytes")
            self.send_header("ETag", f'"{size}-{int(os.path.getmtime(path))}"')
            if code == 206:
                self.send_header("Content-Range", f"bytes {start}-{size - 1}/{size}")
            self.end_headers()
            f.seek(start)
            shutil.copyfileobj(f, self.wfile, 1 << 20)

    def send_zip(self, name, items):
        self.send_response(200)
        self.send_header("Content-Type", "application/zip")
        self.send_header("Content-Disposition", self.attach(name + ".zip"))
        self.end_headers()
        with zipfile.ZipFile(self.wfile, "w", zipfile.ZIP_STORED) as z:
            for path, rel in items:
                z.write(path, rel)

    def do_POST(self):
        # Başka sitelerden istek gönderilmesini engeller
        if self.headers.get("X-Kutu") != "1":
            return self.reply(403)
        u = urlsplit(self.path)
        q = {k: v[0] for k, v in parse_qs(u.query).items()}
        try:
            n = int(self.headers.get("Content-Length", 0))
            if not 0 <= n <= 10 << 20:
                raise ValueError("dosya çok büyük")
            body = self.rfile.read(n)
            if u.path == "/api/giris":
                d = json.loads(body)
                if (d["ad"], d["parola"]) != account():
                    time.sleep(1)
                    return self.reply(401, "Kullanıcı adı veya parola yanlış".encode())
                return self.session()
            if not self.allowed():
                return self.reply(401, "Oturum kapalı, yeniden giriş yapın".encode())
            if u.path == "/api/cikis":
                return self.reply(200, b"ok", extra={"Set-Cookie": "torrent_oturum=; Path=/; Max-Age=0"})
            if u.path == "/api/hesap":
                d = json.loads(body)
                ad, parola = d["ad"].strip(), d["parola"].strip()
                if not ad or len(parola) < 8:
                    raise ValueError("ad boş olamaz, parola en az 8 karakter olmalı")
                if os.environ.get("PANEL_PASSWORD"):
                    raise ValueError("parola PANEL_PASSWORD ile belirlenmiş")
                for name, value in (("kullanici", ad), ("parola", parola)):
                    with open(f"{STATE}/{name}", "w") as f:
                        f.write(value)
                return self.session()
            with lock:
                if u.path == "/api/magnet":
                    add(lt.parse_magnet_uri(body.decode().strip()))
                elif u.path == "/api/torrent":
                    atp = lt.add_torrent_params()
                    atp.ti = lt.torrent_info(lt.bdecode(body))
                    add(atp)
                else:
                    h = torrents()[q["id"]]
                    if u.path == "/api/durdur":
                        h.unset_flags(lt.torrent_flags.auto_managed)
                        h.pause()
                        h.save_resume_data()
                    elif u.path == "/api/devam":
                        h.set_flags(lt.torrent_flags.auto_managed)
                        h.resume()
                        h.save_resume_data()
                    elif u.path == "/api/sil":
                        ses.remove_torrent(h, lt.options_t.delete_files)
                        for ext in ("resume", "bitti", "tmp"):
                            if os.path.exists(f"{STATE}/{q['id']}.{ext}"):
                                os.remove(f"{STATE}/{q['id']}.{ext}")
                    else:
                        return self.reply(404)
            self.reply(200, b"ok")
        except Exception as e:
            self.reply(400, f"Olmadı: {e}".encode())

def main():
    srv = ThreadingHTTPServer(("0.0.0.0", int(os.environ.get("PORT", 8000))), Handler)
    t = threading.Thread(target=worker)
    t.start()
    signal.signal(signal.SIGTERM, lambda *a: threading.Thread(target=srv.shutdown).start())
    srv.serve_forever()
    stop.set()
    t.join()
    for h in ses.get_torrents():
        h.save_resume_data(lt.save_resume_flags_t.save_info_dict)
    time.sleep(3)
    write_alerts()

main()
