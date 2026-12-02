# Smart Kos (Web App PWA)

Aplikasi manajemen kos berbasis **Golang + MySQL (XAMPP) + HTML/Tailwind CSS/HTMX/Alpine.js (PWA Mobile-First)**.

## Cara Menjalankan di Lokal (XAMPP)

1. Buka **XAMPP Control Panel** (`D:\xampp\xampp-control.exe`) lalu klik **Start** pada **MySQL**.
2. Pastikan konfigurasi di `.env` sudah sesuai (default XAMPP: `DB_USER=root`, `DB_PASS=` kosong, `DB_PORT=3306`, `DB_NAME=smart_kos`).
3. Jalankan server dari folder `d:\Smart_kos`:
   ```powershell
   go run ./cmd/server
   ```
   Aplikasi otomatis membuat database `smart_kos`, menjalankan migrasi tabel dari `migrations/001_init.sql`, dan membuat akun awal.
4. Buka di browser: `http://localhost:8080`

## Akun Awal (Development)

- **Pemilik Kos:** HP `081111111111` | Sandi `admin123`
- **Penjaga Kos:** HP `082222222222` | Sandi `guard123`

> Segera ubah kata sandi dan pengaturan rekening/identitas kos melalui menu **Laporan -> Pengaturan & Staf** sebelum dipakai produksi.

## Integrasi Opsional (.env)

- **WA Gateway Otomatis:** Isi `WA_PROVIDER=fonnte` (atau `wablas`) dan `WA_API_TOKEN` agar pengingat tagihan H-3, jatuh tempo, serta kuitansi lunas terkirim otomatis.
- **Payment Gateway:** Siapkan webhook di endpoint `POST /webhooks/payment` saat menghubungkan Midtrans / Tripay / Xendit.
