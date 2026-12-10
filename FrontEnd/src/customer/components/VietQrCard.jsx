import { useEffect, useState } from 'react';
import { QrCode, RefreshCw } from 'lucide-react';
import { buildSepayQrUrl, buildVietQrUrl } from '../../shared/services/walletService.js';

/**
 * Hiển thị mã VietQR cho giao dịch chuyển khoản SePay.
 * Tự động fallback từ img.vietqr.io sang qr.sepay.vn/img nếu nguồn chính lỗi,
 * và luôn giữ kích thước cố định để không bị ẩn khi ảnh trả về dạng SVG.
 */
export default function VietQrCard({
  bankCode = 'VCB',
  receivingAccount = '0000000000',
  amount = 0,
  reference = '',
  accountName = '',
  caption = 'Quét mã VietQR bằng ứng dụng ngân hàng',
  className = '',
}) {
  const [sourceIndex, setSourceIndex] = useState(0);
  const [retryTick, setRetryTick] = useState(0);

  const primaryUrl = buildVietQrUrl({ bankCode, receivingAccount, amount, reference, accountName });
  const fallbackUrl = buildSepayQrUrl({ bankCode, receivingAccount, amount, reference });
  const sources = [primaryUrl, fallbackUrl];

  useEffect(() => {
    setSourceIndex(0);
  }, [primaryUrl, fallbackUrl, retryTick]);

  const currentSrc = sources[sourceIndex] || '';

  return (
    <div className={`flex flex-col items-center rounded-2xl border border-slate-100 bg-white p-3 shadow-soft ${className}`}>
      {currentSrc ? (
        <img
          key={`${sourceIndex}-${retryTick}-${currentSrc}`}
          src={currentSrc}
          alt={`Mã QR thanh toán ${reference}`}
          width={208}
          height={240}
          onError={() => setSourceIndex((prev) => prev + 1)}
          className="h-56 w-52 max-w-full rounded-xl bg-white object-contain"
        />
      ) : (
        <div className="flex h-48 w-48 flex-col items-center justify-center gap-2 rounded-xl bg-surface p-4 text-center text-xs text-muted">
          <QrCode size={28} className="text-slate-400" />
          <p>Không tải được ảnh QR. Bạn có thể chuyển khoản thủ công theo thông tin bên cạnh.</p>
          <button
            type="button"
            onClick={() => setRetryTick((t) => t + 1)}
            className="inline-flex items-center gap-1 rounded-lg border border-slate-200 bg-white px-2.5 py-1 text-xs font-semibold text-brand hover:border-accent"
          >
            <RefreshCw size={12} /> Tải lại QR
          </button>
        </div>
      )}
      {caption && <p className="mt-2 text-center text-xs text-muted">{caption}</p>}
    </div>
  );
}
