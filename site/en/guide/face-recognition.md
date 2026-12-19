# Face Recognition

Desktop and portable Linux builds bundle offline **YuNet + SFace** face recognition models (~39 MB total, powered by OpenCV 4.10.0 / GoCV 0.39.0). Detection, feature extraction, and clustering run locally on CPU — no photos ever leave your machine.

## Enable Recognition

1. Enable and scan at least one bucket in **Settings → Photo sources** (see [Photo Library](/en/guide/photos)).
2. Open **Settings → Face recognition** and click **Enable recognition**.
3. Track progress in **Background tasks** on the Dashboard.

## Bundled Models & Integrity Checks

On first scan, Fily extracts the bundled models to `models/face/` inside the data directory and verifies their SHA-256 on startup (restoring automatically if missing or corrupted):

| Model File | Purpose | License | SHA-256 |
| --- | --- | --- | --- |
| `face_detection_yunet_2023mar.onnx` | Face detection (YuNet) | MIT | `8f2383e4dd3cfbb4553ea8718107fc0423210dc964f9f4280604804ed2552fa4` |
| `face_recognition_sface_2021dec.onnx` | Feature extraction (SFace) | Apache 2.0 | `0ba9fbfa01b5270c96627c4ef784da859931e02f04419c829e83484087c34e79` |

## How the Recognition Pipeline Works

1. **Isolated worker process**: inference runs on CPU in a `face-worker` subprocess with OpenCV capped at `2` threads to keep the system responsive.
2. **Content check**: verifies the photo's `xxh3` checksum before decoding; changed files are deferred until re-indexed.
3. **Decoding & orientation**:
   - Standard formats decode directly via OpenCV.
   - Formats outside OpenCV's codecs (such as HEIC) fall back to `libvips` (`vips autorot`) to apply EXIF orientation once so face coordinates match display orientation.
   - RAW / DNG files use a dedicated fallback path.
4. **Detection & embeddings**:
   - YuNet runs with score threshold `0.85` and NMS threshold `0.3` to locate faces and landmarks.
   - SFace extracts normalized face embeddings and saves `112px` avatar thumbnails.

## Clustering, Naming & Merging Logic

### Thresholds & review queues

- **Named people**: **Photos → People** displays named people by default; click a person to browse their album.
- **To name**: a cluster appears after **5 distinct visible photos** by default. Changing the threshold recomputes the list immediately.
- **To assign**: low-quality detections or ambiguous close matches stay in **To assign** for manual review.

### Representative face selection

During initial clustering, each group picks up to **3 representative faces** from distinct photos based on detection score, face size, head yaw/pose estimated from eye/nose landmarks, and embedding diversity.

### Merge suggestions

- The Photos view highlights suggested merges for review.
- Compare 2–3 representative photos per group and choose **Confirm merge** or **Different people**.
- Marking two groups as **Different people** persists the exclusion so they are not suggested again.

### Manual merging

- Manual merges retain samples from both original groups so future matches to either group flow into the merged person.
- Only eligible, non-review samples from active photo sources are used for matching. Multiple original groups matching the same person count as a single candidate.

## Pause, Retries & Data Backup

- **Pause & resume**: pausing takes effect after the current photo completes; resuming picks up the backlog.
- **Failed photos**: retry automatically with backoff and can be inspected/retried in **Settings → Face recognition**.
- **Storage**:
  - People names, stable IDs, bounding boxes, normalized embeddings, `112px` avatars, and exclusions live in `fily.db`.
  - Enable toggle and threshold settings live in `settings.db`.
  - Removing a photo source hides its samples; deleting a photo clears its embeddings and avatars.
  - Back up both **`fily.db`** and **`settings.db`** to preserve your people library.
