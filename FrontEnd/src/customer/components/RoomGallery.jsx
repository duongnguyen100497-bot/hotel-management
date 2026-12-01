import { useCallback, useEffect, useState } from 'react';
import { ChevronLeft, ChevronRight, Expand, X } from 'lucide-react';
import Photo from './Photo.jsx';

// Bộ sưu tập ảnh phòng + lightbox. `slides`: [{ src?, variant, alt }]
export default function RoomGallery({ slides }) {
  const [open, setOpen] = useState(-1);
  const [lightboxFailed, setLightboxFailed] = useState(false);
  const count = slides.length;
  const secondarySlides = slides.slice(1, 3);
  const extraCount = Math.max(0, count - 3);

  const go = useCallback((d) => setOpen((i) => (i < 0 ? i : (i + d + count) % count)), [count]);

  useEffect(() => {
    setLightboxFailed(false);
  }, [open]);

  useEffect(() => {
    if (open < 0) return undefined;
    const onKey = (e) => {
      if (e.key === 'Escape') setOpen(-1);
      if (e.key === 'ArrowRight') go(1);
      if (e.key === 'ArrowLeft') go(-1);
    };
    document.addEventListener('keydown', onKey);
    document.body.style.overflow = 'hidden';
    return () => {
      document.removeEventListener('keydown', onKey);
      document.body.style.overflow = '';
    };
  }, [open, go]);

  if (!count) return null;

  const current = open >= 0 ? slides[open] : null;

  return (
    <>
      {/* Layout cố định chiều cao trên desktop để ảnh phụ không bao giờ làm vỡ UI */}
      <div className={`grid gap-3 ${count > 1 ? 'md:h-[420px] md:grid-cols-[minmax(0,1fr)_220px] lg:h-[460px] lg:grid-cols-[minmax(0,1fr)_260px]' : ''}`}>
        {/* Ảnh chính */}
        <button
          type="button"
          onClick={() => setOpen(0)}
          className={`group relative block w-full overflow-hidden rounded-3xl focus:outline-none focus-visible:ring-2 focus-visible:ring-accent focus-visible:ring-offset-2 ${
            count > 1 ? 'h-[260px] sm:h-[340px] md:h-full' : 'h-[260px] sm:h-[360px] md:h-[440px]'
          }`}
          aria-label={`Xem ảnh lớn: ${slides[0].alt}`}
        >
          <Photo src={slides[0].src} variant={slides[0].variant} alt={slides[0].alt} className="h-full w-full" />
          <span className="absolute bottom-4 right-4 flex items-center gap-1.5 rounded-full bg-white/95 px-3 py-1.5 text-xs font-semibold text-brand shadow-soft">
            <Expand size={14} /> {count} ảnh
          </span>
        </button>

        {/* Cột ảnh phụ cố định kích thước nằm kế bên ảnh chính (desktop) */}
        {count > 1 && (
          <div className={`hidden min-h-0 gap-3 md:grid ${secondarySlides.length === 1 ? 'md:grid-rows-1' : 'md:grid-rows-2'}`}>
            {secondarySlides.map((slide, idx) => {
              const slideIndex = idx + 1;
              const showMoreOverlay = idx === secondarySlides.length - 1 && extraCount > 0;
              return (
                <button
                  key={slideIndex}
                  type="button"
                  onClick={() => setOpen(slideIndex)}
                  className="group relative block h-full min-h-0 w-full overflow-hidden rounded-2xl focus:outline-none focus-visible:ring-2 focus-visible:ring-accent focus-visible:ring-offset-2"
                  aria-label={`Xem ảnh lớn: ${slide.alt}`}
                >
                  <Photo src={slide.src} variant={slide.variant} alt={slide.alt} className="h-full w-full" />
                  {showMoreOverlay && (
                    <span className="absolute inset-0 flex items-center justify-center bg-brand-dark/55 text-base font-bold text-white backdrop-blur-[1px] transition group-hover:bg-brand-dark/65">
                      +{extraCount} ảnh
                    </span>
                  )}
                </button>
              );
            })}
          </div>
        )}

        {/* Dải ảnh phụ cố định kích thước gọn gàng trên mobile */}
        {count > 1 && (
          <div className="flex gap-2 overflow-x-auto pb-1 md:hidden">
            {slides.slice(1).map((slide, idx) => {
              const slideIndex = idx + 1;
              return (
                <button
                  key={slideIndex}
                  type="button"
                  onClick={() => setOpen(slideIndex)}
                  className="group relative h-16 w-24 shrink-0 overflow-hidden rounded-xl focus:outline-none focus-visible:ring-2 focus-visible:ring-accent"
                  aria-label={`Xem ảnh lớn: ${slide.alt}`}
                >
                  <Photo src={slide.src} variant={slide.variant} alt={slide.alt} className="h-full w-full" />
                </button>
              );
            })}
          </div>
        )}
      </div>

      {/* Lightbox: chỉ mở khi click vào ảnh, hiển thị đúng tỷ lệ/kích thước gốc của ảnh */}
      {current && (
        <div
          className="fixed inset-0 z-[60] flex flex-col bg-brand-dark/95"
          role="dialog"
          aria-modal="true"
          aria-label="Thư viện ảnh phòng"
          onClick={() => setOpen(-1)}
        >
          <div className="flex items-center justify-between px-4 py-3 text-white" onClick={(e) => e.stopPropagation()}>
            <p className="truncate pr-4 text-sm">{open + 1} / {count} – {current.alt}</p>
            <button
              type="button"
              onClick={() => setOpen(-1)}
              className="flex h-10 w-10 shrink-0 items-center justify-center rounded-full hover:bg-white/10"
              aria-label="Đóng"
            >
              <X size={22} />
            </button>
          </div>

          <div className="relative flex min-h-0 flex-1 items-center justify-center px-14 pb-4">
            {count > 1 && (
              <button
                type="button"
                onClick={(e) => { e.stopPropagation(); go(-1); }}
                className="absolute left-3 z-10 flex h-11 w-11 items-center justify-center rounded-full bg-white/15 text-white hover:bg-white/25"
                aria-label="Ảnh trước"
              >
                <ChevronLeft size={24} />
              </button>
            )}

            {current.src && !lightboxFailed ? (
              <img
                key={current.src}
                src={current.src}
                alt={current.alt}
                onClick={(e) => e.stopPropagation()}
                onError={() => setLightboxFailed(true)}
                className="max-h-[78vh] max-w-[88vw] h-auto w-auto rounded-2xl object-contain shadow-2xl"
              />
            ) : (
              <div onClick={(e) => e.stopPropagation()} className="aspect-[4/3] max-h-[78vh] w-full max-w-4xl">
                <Photo variant={current.variant} alt={current.alt} className="h-full w-full rounded-2xl" />
              </div>
            )}

            {count > 1 && (
              <button
                type="button"
                onClick={(e) => { e.stopPropagation(); go(1); }}
                className="absolute right-3 z-10 flex h-11 w-11 items-center justify-center rounded-full bg-white/15 text-white hover:bg-white/25"
                aria-label="Ảnh sau"
              >
                <ChevronRight size={24} />
              </button>
            )}
          </div>

          {count > 1 && (
            <div className="flex justify-center gap-2 overflow-x-auto px-4 pb-4" onClick={(e) => e.stopPropagation()}>
              {slides.map((slide, idx) => (
                <button
                  key={idx}
                  type="button"
                  onClick={() => setOpen(idx)}
                  className={`relative h-12 w-16 shrink-0 overflow-hidden rounded-lg border-2 transition ${
                    idx === open ? 'border-white opacity-100' : 'border-transparent opacity-55 hover:opacity-90'
                  }`}
                  aria-label={`Chọn ảnh ${idx + 1}`}
                >
                  <Photo src={slide.src} variant={slide.variant} alt={slide.alt} className="h-full w-full" />
                </button>
              ))}
            </div>
          )}
        </div>
      )}
    </>
  );
}
