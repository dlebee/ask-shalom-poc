# uv run --with kaldi-native-fbank --with numpy fbank.py > fbank.json
import json, kaldi_native_fbank as knf, numpy as np
s = np.arange(8000) / 16000
x = (0.3 * np.sin(2 * np.pi * (200 + 900 * s) * s) + 0.1 * np.sin(2 * np.pi * 3100 * s)).astype("float32")
o = knf.FbankOptions()
o.frame_opts.dither, o.mel_opts.num_bins, o.frame_opts.window_type = 0, 80, "hamming"
f = knf.OnlineFbank(o)
f.accept_waveform(16000, (x * 32768).tolist())
f.input_finished()
m = np.stack([f.get_frame(i) for i in range(f.num_frames_ready)])
print(json.dumps(np.round(m - m.mean(0), 4).tolist()))
