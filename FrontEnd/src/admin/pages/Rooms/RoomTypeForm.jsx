import { useEffect, useRef, useState } from 'react';
import { ImagePlus, Loader2, Star, Trash2 } from 'lucide-react';
import Modal from '../../components/common/Modal.jsx';
import Toggle from '../../components/common/Toggle.jsx';
import { Input, Textarea } from '../../components/common/FormField.jsx';
import useForm from '../../hooks/useForm.js';
import mediaService from '../../services/mediaService.js';
import { useToast } from '../../../shared/contexts/ToastContext.jsx';
import { firstError, positiveNumber, required } from '../../../shared/utils/validators.js';

const ALLOWED_IMAGE_MIMES = new Set(['image/jpeg', 'image/png', 'image/webp']);
const MAX_UPLOAD_BYTES = 5 * 1024 * 1024;

const EMPTY = {
  code: '',
  name: '',
  baseNightlyRate: '',
  capacity: 2,
  areaSqm: '',
  bedType: '',
  amenitiesText: 'wifi, tv, ac',
  description: '',
  isBookable: true,
};

const validate = (v) => ({
  code: firstError(
    required(v.code, 'Mã hạng phòng'),
    /^[A-Za-z0-9_-]{2,16}$/.test(String(v.code || '').trim()) ? '' : 'Mã gồm 2-16 ký tự chữ/số',
  ),
  name: required(v.name, 'Tên hạng phòng'),
  baseNightlyRate: firstError(
    required(v.baseNightlyRate, 'Giá niêm yết (chưa VAT)'),
    positiveNumber(v.baseNightlyRate, 'Giá niêm yết'),
  ),
  capacity: firstError(required(v.capacity, 'Sức chứa'), positiveNumber(v.capacity, 'Sức chứa')),
});

export default function RoomTypeForm({ open, roomType, onClose, onSubmit, onMediaChanged }) {
  const isEdit = Boolean(roomType);
  const toast = useToast();
  const fileRef = useRef(null);
  const [saving, setSaving] = useState(false);
  const [uploadProgress, setUploadProgress] = useState(null);
  const [mediaList, setMediaList] = useState([]);
  const uploading = Boolean(uploadProgress);
  const { values, errors, setValues, handleChange, handleSubmit, reset } = useForm(EMPTY, validate);

  useEffect(() => {
    if (!open) return;
    if (roomType) {
      reset({
        code: roomType.code || '',
        name: roomType.name || '',
        baseNightlyRate: String(roomType.baseNightlyRateNum ?? roomType.baseNightlyRate ?? ''),
        capacity: roomType.capacity ?? 2,
        areaSqm: roomType.areaSqm != null ? String(roomType.areaSqmNum ?? roomType.areaSqm) : '',
        bedType: roomType.bedType || '',
        amenitiesText: Array.isArray(roomType.amenities) ? roomType.amenities.join(', ') : '',
        description: roomType.description || '',
        isBookable: Boolean(roomType.isBookable),
      });
      setMediaList(Array.isArray(roomType.media) ? roomType.media : []);
    } else {
      reset(EMPTY);
      setMediaList([]);
    }
  }, [open, roomType, reset]);

  const submit = async (v) => {
    setSaving(true);
    try {
      const amenities = String(v.amenitiesText || '')
        .split(',')
        .map((s) => s.trim())
        .filter(Boolean);

      await onSubmit({
        code: v.code.trim().toUpperCase(),
        name: v.name.trim(),
        baseNightlyRate: Number(v.baseNightlyRate),
        currency: roomType?.currency || 'VND',
        capacity: Number(v.capacity),
        areaSqm: v.areaSqm !== '' ? Number(v.areaSqm) : null,
        bedType: v.bedType.trim(),
        amenities,
        description: v.description.trim(),
        isBookable: Boolean(v.isBookable),
        version: roomType?.version,
      });
    } finally {
      setSaving(false);
    }
  };

  const handleUpload = async (e) => {
    const files = Array.from(e.target.files || []);
    e.target.value = '';
    if (files.length === 0 || !roomType?.id) return;

    const validFiles = [];
    const rejectedNames = [];
    files.forEach((f) => {
      if (!ALLOWED_IMAGE_MIMES.has((f.type || '').toLowerCase()) || f.size > MAX_UPLOAD_BYTES) {
        rejectedNames.push(f.name);
      } else {
        validFiles.push(f);
      }
    });

    if (rejectedNames.length > 0) {
      toast.error(`Bỏ qua ${rejectedNames.length} file không hợp lệ (chỉ nhận JPG/PNG/WebP tối đa 5MB).`);
    }
    if (validFiles.length === 0) return;

    let currentCount = mediaList.length;
    let hasCover = mediaList.some((m) => m.isCover);
    let succeeded = 0;
    const failed = [];

    for (let i = 0; i < validFiles.length; i += 1) {
      const file = validFiles[i];
      setUploadProgress({ current: i + 1, total: validFiles.length });
      const makeCover = !hasCover && i === 0;
      try {
        // eslint-disable-next-line no-await-in-loop
        const asset = await mediaService.uploadAndLink(file, {
          roomTypeId: roomType.id,
          sortOrder: currentCount,
          isCover: makeCover,
        });
        currentCount += 1;
        if (makeCover) hasCover = true;
        succeeded += 1;
        setMediaList((prev) => [...prev, { mediaId: asset.id, url: asset.url, isCover: makeCover }]);
      } catch (err) {
        failed.push(`${file.name}: ${err.message || 'lỗi tải lên'}`);
      }
    }

    setUploadProgress(null);

    if (succeeded > 0) {
      toast.success(
        validFiles.length === 1
          ? 'Đã tải ảnh lên MinIO thành công'
          : `Đã tải thành công ${succeeded}/${validFiles.length} ảnh lên MinIO`,
      );
      onMediaChanged?.();
    }
    if (failed.length > 0) {
      toast.error(`Có ${failed.length} ảnh tải thất bại (${failed[0]})`);
    }
  };

  const handleSetCover = async (mediaId) => {
    if (!roomType?.id) return;
    try {
      await mediaService.setRoomTypeCover(roomType.id, mediaId);
      setMediaList((prev) =>
        prev.map((m) => ({
          ...m,
          isCover: (m.mediaId || m.id) === mediaId,
        })),
      );
      toast.success('Đã đặt làm ảnh bìa');
      onMediaChanged?.();
    } catch (err) {
      toast.error(err.message);
    }
  };

  const handleDeleteMedia = async (mediaId) => {
    try {
      await mediaService.deleteMedia(mediaId);
      setMediaList((prev) => prev.filter((m) => (m.mediaId || m.id) !== mediaId));
      toast.success('Đã xóa ảnh');
      onMediaChanged?.();
    } catch (err) {
      toast.error(err.message);
    }
  };

  return (
    <Modal
      open={open}
      onClose={saving || uploading ? undefined : onClose}
      title={isEdit ? `Chỉnh sửa hạng phòng ${roomType.code}` : 'Thêm hạng phòng mới'}
      size="lg"
      footer={
        <>
          <button type="button" className="btn-secondary" onClick={onClose} disabled={saving || uploading}>
            Hủy bỏ
          </button>
          <button type="submit" form="room-type-form" className="btn-primary" disabled={saving || uploading}>
            {saving && <Loader2 size={16} className="animate-spin" />}
            {isEdit ? 'Lưu thay đổi' : 'Thêm hạng phòng'}
          </button>
        </>
      }
    >
      <form id="room-type-form" onSubmit={handleSubmit(submit)} noValidate className="grid grid-cols-1 gap-4 sm:grid-cols-2">
        <Input
          label="Mã hạng phòng"
          name="code"
          value={values.code}
          onChange={handleChange}
          error={errors.code}
          placeholder="VD: DLX"
          disabled={isEdit}
          readOnly={isEdit}
          required
        />
        <Input
          label="Tên hạng phòng"
          name="name"
          value={values.name}
          onChange={handleChange}
          error={errors.name}
          placeholder="VD: Deluxe City View"
          required
        />
        <Input
          label="Giá niêm yết / đêm (VND, chưa VAT)"
          name="baseNightlyRate"
          type="number"
          min="0"
          step="10000"
          value={values.baseNightlyRate}
          onChange={handleChange}
          error={errors.baseNightlyRate}
          required
        />
        <Input
          label="Sức chứa tiêu chuẩn (người)"
          name="capacity"
          type="number"
          min="1"
          value={values.capacity}
          onChange={handleChange}
          error={errors.capacity}
          required
        />
        <Input
          label="Diện tích (m²)"
          name="areaSqm"
          type="number"
          min="1"
          step="0.5"
          value={values.areaSqm}
          onChange={handleChange}
          placeholder="VD: 34"
        />
        <Input
          label="Loại giường"
          name="bedType"
          value={values.bedType}
          onChange={handleChange}
          placeholder="VD: 1 Giường King"
        />
        <Input
          label="Tiện nghi (phân cách bằng dấu phẩy)"
          name="amenitiesText"
          value={values.amenitiesText}
          onChange={handleChange}
          placeholder="wifi, tv, ac, minibar, bathtub"
          className="sm:col-span-2"
        />
        <Textarea
          label="Mô tả"
          name="description"
          value={values.description}
          onChange={handleChange}
          className="sm:col-span-2"
        />
        <div className="flex items-center justify-between rounded-lg border border-slate-200 px-3 py-2.5 sm:col-span-2">
          <div>
            <p className="text-sm font-medium text-slate-700">Cho phép đặt trực tuyến</p>
            <p className="text-xs text-slate-400">Hiển thị hạng phòng này trên website khách hàng.</p>
          </div>
          <Toggle
            checked={Boolean(values.isBookable)}
            onChange={(isBookable) => setValues((v) => ({ ...v, isBookable }))}
            label="Cho phép đặt trực tuyến"
          />
        </div>
      </form>

      {isEdit && (
        <div className="mt-5 border-t border-slate-100 pt-4">
          <div className="mb-3 flex items-center justify-between">
            <div>
              <p className="text-sm font-semibold text-navy-900">Hình ảnh hạng phòng (MinIO)</p>
              <p className="text-xs text-slate-400">Tải ảnh trực tiếp lên MinIO và gắn vào hạng phòng.</p>
            </div>
            <button
              type="button"
              className="btn-secondary !py-1.5 text-xs"
              disabled={uploading}
              onClick={() => fileRef.current?.click()}
            >
              {uploading ? <Loader2 size={14} className="animate-spin" /> : <ImagePlus size={14} />}
              {uploadProgress ? `Đang tải ${uploadProgress.current}/${uploadProgress.total}...` : 'Tải nhiều ảnh'}
            </button>
            <input
              ref={fileRef}
              type="file"
              accept="image/jpeg,image/png,image/webp"
              multiple
              className="hidden"
              onChange={handleUpload}
            />
          </div>
          {mediaList.length === 0 ? (
            <p className="rounded-lg bg-slate-50 py-4 text-center text-xs text-slate-400">
              Chưa có ảnh MinIO (Website khách hàng sẽ dùng ảnh minh họa mặc định).
            </p>
          ) : (
            <div className="grid grid-cols-3 gap-2.5 sm:grid-cols-4">
              {mediaList.map((m) => {
                const mid = m.mediaId || m.id;
                return (
                  <div key={mid} className="group relative overflow-hidden rounded-lg border border-slate-200">
                    <img src={m.url} alt="" className="h-20 w-full object-cover" />
                    {m.isCover ? (
                      <span className="absolute left-1 top-1 rounded bg-navy-900/80 px-1.5 py-0.5 text-[10px] font-medium text-white">
                        Ảnh bìa
                      </span>
                    ) : (
                      <button
                        type="button"
                        onClick={() => handleSetCover(mid)}
                        className="absolute left-1 top-1 rounded bg-navy-900/75 p-1 text-white opacity-0 transition-opacity hover:bg-navy-900 group-hover:opacity-100"
                        title="Đặt làm ảnh bìa"
                      >
                        <Star size={12} />
                      </button>
                    )}
                    <button
                      type="button"
                      onClick={() => handleDeleteMedia(mid)}
                      className="absolute right-1 top-1 rounded bg-red-600/90 p-1 text-white opacity-0 transition-opacity group-hover:opacity-100"
                      title="Xóa ảnh"
                    >
                      <Trash2 size={12} />
                    </button>
                  </div>
                );
              })}
            </div>
          )}
        </div>
      )}
    </Modal>
  );
}
