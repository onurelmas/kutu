<?php
// Kutu: yedekten kurulan WordPress'in adresini ve başlığını değiştirir.
mysqli_report(MYSQLI_REPORT_OFF);
function kutu_env($k, $d = '') { $v = getenv($k); return $v === false ? $d : $v; }
$host = explode(':', kutu_env('WORDPRESS_DB_HOST', 'mysql'), 2);
$db = @new mysqli($host[0], kutu_env('WORDPRESS_DB_USER'), kutu_env('WORDPRESS_DB_PASSWORD'), kutu_env('WORDPRESS_DB_NAME'), (int) ($host[1] ?? 3306));
if ($db->connect_errno) {
    exit(75);
}
$db->close();

$_SERVER['HTTP_HOST'] = 'localhost';
$_SERVER['REQUEST_URI'] = '/';
define('WP_INSTALLING', true);
require '/var/www/html/wp-load.php';
global $wpdb;

if (kutu_env('KUTU_ADIM') === 'oku') {
    if (is_blog_installed()) {
        echo 'KUTU_URL=' . $wpdb->get_var("SELECT option_value FROM {$wpdb->options} WHERE option_name = 'siteurl'") . "\n";
    }
    echo "KUTU_TAMAM\n";
    exit(0);
}

function kutu_nesne($v) {
    if (is_object($v)) {
        return true;
    }
    foreach (is_array($v) ? $v : [] as $x) {
        if (kutu_nesne($x)) {
            return true;
        }
    }
    return false;
}

// Serileştirilmiş değerlerde uzunluklar bozulmasın diye çözülüp yeniden yazılır
function kutu_degistir($v, $map, &$skipped) {
    if (is_array($v)) {
        foreach ($v as $k => $x) {
            $v[$k] = kutu_degistir($x, $map, $skipped);
        }
        return $v;
    }
    if (!is_string($v)) {
        return $v;
    }
    if (is_serialized($v)) {
        $data = @unserialize(trim($v), ['allowed_classes' => false]);
        if ($data === false && trim($v) !== 'b:0;') {
            return $v;
        }
        if (kutu_nesne($data)) {
            $skipped++;
            return $v;
        }
        $new = kutu_degistir($data, $map, $skipped);
        return $new === $data ? $v : serialize($new);
    }
    foreach ($map as $from => $to) {
        $v = preg_replace_callback('~' . preg_quote($from, '~') . '(?![A-Za-z0-9-]|\.[A-Za-z0-9]|:\d)~', function () use ($to) { return $to; }, $v) ?? $v;
    }
    return $v;
}

$from = rtrim(kutu_env('KUTU_ESKI'), '/');
$to = rtrim(kutu_env('KUTU_YENI'), '/');
$changed = 0;
$skipped = 0;
if ($from !== '' && $to !== '' && $from !== $to) {
    if (is_multisite()) {
        fwrite(STDERR, "çoklu site (multisite) adresi otomatik değiştirilemiyor\n");
        exit(1);
    }
    $map = [$from => $to, str_replace('/', '\/', $from) => str_replace('/', '\/', $to)];
    $like = '%' . $wpdb->esc_like((string) parse_url($from, PHP_URL_HOST)) . '%';
    $columns = [
        [$wpdb->options, 'option_id', 'option_value'],
        [$wpdb->posts, 'ID', 'post_content'],
        [$wpdb->posts, 'ID', 'post_excerpt'],
        [$wpdb->postmeta, 'meta_id', 'meta_value'],
        [$wpdb->usermeta, 'umeta_id', 'meta_value'],
        [$wpdb->termmeta, 'meta_id', 'meta_value'],
        [$wpdb->commentmeta, 'meta_id', 'meta_value'],
        [$wpdb->comments, 'comment_ID', 'comment_content'],
    ];
    foreach ($columns as [$table, $id, $column]) {
        $ids = $wpdb->get_col($wpdb->prepare("SELECT $id FROM $table WHERE $column LIKE %s", $like));
        foreach ($ids as $row) {
            $old = $wpdb->get_var($wpdb->prepare("SELECT $column FROM $table WHERE $id = %d", $row));
            $new = kutu_degistir($old, $map, $skipped);
            if ($new !== $old) {
                if ($wpdb->update($table, [$column => $new], [$id => $row]) === false) {
                    fwrite(STDERR, "veritabanı güncellenemedi: {$wpdb->last_error}\n");
                    exit(1);
                }
                $changed++;
            }
        }
    }
}
if (kutu_env('KUTU_BASLIK') !== '') {
    update_option('blogname', kutu_env('KUTU_BASLIK'));
}
echo "KUTU_TAMAM güncellenen kayıt: $changed, dokunulmayan: $skipped\n";
