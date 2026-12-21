export const FULL_SIDE = 2048;
export const THUMB_SIDE = 480;
const QUALITY = 0.85;
const MAX_FULL_BYTES = 4 * 1024 * 1024;

export interface PreparedPhoto {
	full: Blob;
	thumb: Blob;
	width: number;
	height: number;
}

export class UnsupportedImageError extends Error {
	constructor() {
		super('unsupported image');
	}
}

/** Fits width × height inside a square of the given side, keeping the aspect ratio. */
export function fit(width: number, height: number, side: number): { width: number; height: number } {
	const scale = Math.min(1, side / Math.max(width, height));
	return { width: Math.max(1, Math.round(width * scale)), height: Math.max(1, Math.round(height * scale)) };
}

function encode(image: ImageBitmap, side: number, quality: number): Promise<Blob> {
	const size = fit(image.width, image.height, side);
	const canvas = document.createElement('canvas');
	canvas.width = size.width;
	canvas.height = size.height;
	const ctx = canvas.getContext('2d');
	if (!ctx) return Promise.reject(new UnsupportedImageError());
	ctx.imageSmoothingQuality = 'high';
	ctx.drawImage(image, 0, 0, size.width, size.height);
	return new Promise((resolve, reject) =>
		canvas.toBlob((blob) => (blob ? resolve(blob) : reject(new UnsupportedImageError())), 'image/jpeg', quality)
	);
}

/**
 * Resizes a picked image to a full-size JPEG and a thumbnail. Redrawing through a canvas also
 * drops EXIF data such as the GPS position; the orientation is applied to the pixels first.
 */
export async function preparePhoto(file: Blob): Promise<PreparedPhoto> {
	let image: ImageBitmap;
	try {
		image = await createImageBitmap(file, { imageOrientation: 'from-image' });
	} catch {
		throw new UnsupportedImageError();
	}
	try {
		let full = await encode(image, FULL_SIDE, QUALITY);
		// Very detailed pictures can still exceed the server's limit at this size.
		if (full.size > MAX_FULL_BYTES) full = await encode(image, FULL_SIDE, 0.7);
		const thumb = await encode(image, THUMB_SIDE, 0.8);
		return { full, thumb, ...fit(image.width, image.height, FULL_SIDE) };
	} finally {
		image.close();
	}
}
