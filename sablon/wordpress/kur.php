<?php
// Kutu: WordPress'i paneldeki ayarlarla kurar. Sonraki açılışlarda yalnızca panelde
// değiştirilen ayarı uygular; WordPress içinden yapılan değişiklikleri ezmez.
if (PHP_SAPI !== 'cli') {
    exit(1);
}

mysqli_report(MYSQLI_REPORT_OFF);
$host = explode(':', (string) getenv('WORDPRESS_DB_HOST'), 2);
$db = @new mysqli($host[0], getenv('WORDPRESS_DB_USER'), getenv('WORDPRESS_DB_PASSWORD'), getenv('WORDPRESS_DB_NAME'), (int) ($host[1] ?? 3306));
if ($db->connect_errno) {
    fwrite(STDERR, "Kutu: veritabanı bekleniyor\n");
    exit(1);
}
$db->close();

$now = [];
foreach (['baslik' => 'BASLIK', 'kullanici' => 'KULLANICI', 'eposta' => 'EPOSTA', 'parola' => 'PASSWORD', 'adres' => 'ADRES', 'dil' => 'DIL'] as $k => $env) {
    $now[$k] = (string) getenv('KUTU_WP_' . $env);
}
$now['adres'] = rtrim($now['adres'], '/');

$u = parse_url($now['adres']);
$_SERVER['HTTP_HOST'] = ($u['host'] ?? 'localhost') . (isset($u['port']) ? ':' . $u['port'] : '');
$_SERVER['REQUEST_URI'] = '/';

define('WP_INSTALLING', true);
require '/var/www/html/wp-load.php';
require_once ABSPATH . 'wp-admin/includes/upgrade.php';
require_once ABSPATH . 'wp-admin/includes/file.php';
require_once ABSPATH . 'wp-admin/includes/translation-install.php';

$fresh = !is_blog_installed();
if ($fresh) {
    $locale = '';
    if ($now['dil'] !== 'en_US') {
        if (wp_download_language_pack($now['dil'])) {
            $locale = $now['dil'];
            load_default_textdomain($locale);
            $GLOBALS['wp_locale'] = new WP_Locale();
        } else {
            fwrite(STDERR, "Kutu: dil paketi indirilemedi, site İngilizce kuruluyor\n");
        }
    }
    wp_install($now['baslik'], $now['kullanici'], $now['eposta'], true, '', wp_slash($now['parola']), $locale);
}

$last = get_option('kutu_son');
if (!is_array($last)) {
    // İlk kurulum (ya da yarıda kesilmiş kurulum): yönetici hesabını garantiye al
    $id = username_exists($now['kullanici']);
    if (!$id) {
        $id = wp_create_user($now['kullanici'], wp_slash($now['parola']), $now['eposta']);
    }
    if (is_wp_error($id)) {
        fwrite(STDERR, 'Kutu: yönetici oluşturulamadı: ' . $id->get_error_message() . "\n");
        exit(1);
    }
    (new WP_User($id))->set_role('administrator');
    update_option('siteurl', $now['adres']);
    update_option('home', $now['adres']);
} else {
    $id = $last['id'];
    if ($now['baslik'] !== $last['baslik']) {
        update_option('blogname', $now['baslik']);
    }
    if ($now['adres'] !== $last['adres']) {
        update_option('siteurl', $now['adres']);
        update_option('home', $now['adres']);
    }
    if (get_userdata($id)) {
        if ($now['eposta'] !== $last['eposta']) {
            update_option('admin_email', $now['eposta']);
            wp_update_user(['ID' => $id, 'user_email' => $now['eposta']]);
        }
        if (!wp_check_password($now['parola'], $last['parola'])) {
            wp_set_password(wp_slash($now['parola']), $id);
        }
    }
}

update_option('kutu_son', [
    'id' => (int) $id,
    'baslik' => $now['baslik'],
    'eposta' => $now['eposta'],
    'adres' => $now['adres'],
    'parola' => wp_hash_password($now['parola']),
], false);

touch('/tmp/kutu-kuruldu');
fwrite(STDERR, $fresh ? "Kutu: WordPress kuruldu\n" : "Kutu: WordPress hazır\n");
