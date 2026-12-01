import api from '../../shared/services/api.js';

const mediaService = {
  async requestUpload(file) {
    const { data } = await api.post('/media/uploads', {
      fileName: file.name,
      contentType: file.type || 'application/octet-stream',
    });
    return data?.data || data;
  },

  async completeUpload(mediaId, { roomId, roomTypeId, sortOrder = 0, isCover = false } = {}) {
    const body = { sortOrder: Number(sortOrder) || 0, isCover: Boolean(isCover) };
    if (roomId) body.roomId = roomId;
    if (roomTypeId) body.roomTypeId = roomTypeId;
    const { data } = await api.post(`/media/${mediaId}/complete`, body);
    return data?.data || data;
  },

  // 3 bước chuẩn: 1. Xin presigned URL -> 2. PUT binary thẳng lên MinIO -> 3. Xác nhận complete & gắn vào room/roomType
  async uploadAndLink(file, options = {}) {
    const ticket = await mediaService.requestUpload(file);
    const uploadUrl = ticket.uploadUrl || ticket.presignedUrl;
    const mediaId = ticket.mediaId || ticket.id;

    if (!uploadUrl || !mediaId) {
      throw new Error('Máy chủ không trả về liên kết tải ảnh hợp lệ');
    }

    const putRes = await fetch(uploadUrl, {
      method: 'PUT',
      headers: { 'Content-Type': file.type || 'application/octet-stream' },
      body: file,
    });
    if (!putRes.ok) {
      throw new Error(`Tải ảnh lên MinIO thất bại (HTTP ${putRes.status})`);
    }

    return mediaService.completeUpload(mediaId, options);
  },

  async setRoomTypeCover(roomTypeId, mediaId) {
    const { data } = await api.patch(`/room-types/${roomTypeId}/media/${mediaId}`, {
      isCover: true,
    });
    return data?.data || data;
  },

  async deleteMedia(mediaId) {
    const { data } = await api.delete(`/media/${mediaId}`);
    return data?.data || data;
  },
};

export default mediaService;
