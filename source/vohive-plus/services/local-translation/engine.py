"""CPU-only, offline recognition/translation/synthesis. No network or transcript logs."""
from dataclasses import dataclass
from pathlib import Path
from types import SimpleNamespace
import re
import time
import numpy as np
import ctranslate2
import sentencepiece as spm
import sherpa_onnx

ASR_DIR = 'sherpa-onnx-sense-voice-zh-en-ja-ko-yue-int8-2024-07-17'
MODEL_NAME = 'vohive-local-opus-mt'

def resample(samples, old_rate, new_rate):
 samples = np.asarray(samples, dtype=np.float32)
 if old_rate == new_rate or len(samples) == 0: return samples
 if new_rate < old_rate:
  cutoff = .92 * new_rate / old_rate
  taps = cutoff * np.sinc(cutoff * np.arange(-31, 32)) * np.hamming(63)
  samples = np.convolve(samples, taps / taps.sum(), mode='same')
 count = int(round(len(samples)*new_rate/old_rate))
 return np.interp(np.arange(count)*old_rate/new_rate, np.arange(len(samples)), samples).astype(np.float32)

class InputResampler:
 def __init__(self):
  cutoff=.92*16000/24000
  taps=cutoff*np.sinc(cutoff*np.arange(-31,32))*np.hamming(63)
  self.taps=taps/taps.sum()
  self.history=np.zeros(62,dtype=np.float32)
  self.total=0
  self.next_position=0.0
  self.last=None
 def accept(self,samples):
  samples=np.asarray(samples,dtype=np.float32)
  if not len(samples):return np.empty(0,dtype=np.float32)
  joined=np.concatenate([self.history,samples])
  filtered=np.convolve(joined,self.taps,mode='valid')
  self.history=joined[-62:]
  start=self.total
  self.total+=len(samples)
  values=filtered if self.last is None else np.concatenate([[self.last],filtered])
  first=start if self.last is None else start-1
  positions=np.arange(self.next_position,self.total-1+1e-9,1.5)
  out=np.interp(positions,np.arange(first,self.total),values).astype(np.float32)
  self.next_position+=len(positions)*1.5
  self.last=filtered[-1]
  return out

@dataclass
class Interpretation:
 audio: np.ndarray
 translated: str
 mt_seconds: float
 tts_seconds: float

class Engine:
 def __init__(self, root):
  root = Path(root)
  asr = root / 'speech' / ASR_DIR
  self.vad_config = sherpa_onnx.VadModelConfig(silero_vad=sherpa_onnx.SileroVadModelConfig(
   model=str(root/'silero_vad.onnx'), min_silence_duration=.55, min_speech_duration=.2,
   max_speech_duration=6.0), sample_rate=16000, num_threads=1, provider='cpu')
  self.recognizer = sherpa_onnx.OfflineRecognizer.from_sense_voice(
   model=str(asr/'model.int8.onnx'), tokens=str(asr/'tokens.txt'), num_threads=1,
   provider='cpu', language='auto', use_itn=True)
  self.translators = {}
  self.tokenizers = {}
  self.tts = {}
  for language, folder in [('en','mt-zh-en'), ('zh','mt-en-zh')]:
   path = root/folder
   self.translators[language] = ctranslate2.Translator(str(path/'ct2'), device='cpu', compute_type='int8', inter_threads=1, intra_threads=1)
   self.tokenizers[language] = (spm.SentencePieceProcessor(model_file=str(path/'source.spm')), spm.SentencePieceProcessor(model_file=str(path/'target.spm')))
   tts = root/'speech'/('matcha-icefall-zh-baker' if language=='zh' else 'matcha-icefall-en_US-ljspeech')
   model = sherpa_onnx.OfflineTtsModelConfig(matcha=sherpa_onnx.OfflineTtsMatchaModelConfig(
    acoustic_model=str(tts/'model-steps-3.onnx'), vocoder=str(root/'vocos-22khz-univ.onnx'),
    lexicon=str(tts/'lexicon.txt') if language=='zh' else '', tokens=str(tts/'tokens.txt'),
    data_dir=str(tts/'espeak-ng-data') if language=='en' else '', dict_dir=str(tts/'dict') if language=='zh' else ''), num_threads=1, provider='cpu', debug=False)
   rules=','.join(str(tts/f) for f in ['phone.fst','date.fst','number.fst']) if language=='zh' else ''
   self.tts[language] = sherpa_onnx.OfflineTts(sherpa_onnx.OfflineTtsConfig(model=model, rule_fsts=rules, max_num_sentences=1))

 def new_stream(self):
  return SimpleNamespace(vad=sherpa_onnx.VoiceActivityDetector(self.vad_config,buffer_size_in_seconds=12),
   resampler=InputResampler(), pending=np.empty(0,dtype=np.float32),
   history=np.empty(0,dtype=np.float32), total=0, consumed_end=0)

 def feed(self, stream, samples):
  frames=stream.resampler.accept(samples)
  return self.feed16(stream,frames)

 def feed16(self, stream, frames):
  stream.history=np.concatenate([stream.history,frames])[-16000*12:]
  stream.total+=len(frames)
  stream.pending=np.concatenate([stream.pending,frames])
  while len(stream.pending)>=512:
   stream.vad.accept_waveform(stream.pending[:512])
   stream.pending=stream.pending[512:]
  results=[]
  while not stream.vad.empty():
   segment=stream.vad.front
   # Retain quiet word onsets before the detector crosses its speech threshold.
   # Do not repeat speech already consumed by a preceding forced-length segment.
   origin=stream.total-len(stream.history)
   begin=max(origin,stream.consumed_end,segment.start-8000)
   end=min(stream.total,segment.start+len(segment.samples))
   utterance=stream.history[begin-origin:end-origin]
   stream.consumed_end=end
   # Keep silence out of the recognizer, even on a forced length boundary.
   if len(utterance)>=3200 and np.sqrt(np.mean(np.square(utterance)))>.002:
    text=self.recognize(utterance,16000)
    if text:results.append(text)
   stream.vad.pop()
  return ' '.join(results) if results else None

 def recognize(self, samples, sample_rate):
  stream = self.recognizer.create_stream()
  stream.accept_waveform(sample_rate, samples)
  self.recognizer.decode_stream(stream)
  return stream.result.text.strip()

 def translate(self, text, target):
  if target not in ('en','zh'): raise ValueError('Unsupported target')
  text = text.strip()
  if not text or len(text)>600: raise ValueError('Invalid utterance length')
  if target=='zh': text=text.lower()
  else: text=re.sub(r'(?<=[\u4e00-\u9fff])\s+(?=[\u4e00-\u9fff])','',text)
  source, destination = self.tokenizers[target]
  tokens = source.encode(text, out_type=str)
  if target=='zh': tokens=['>>cmn_Hans<<']+tokens
  result = self.translators[target].translate_batch([tokens], beam_size=2, max_decoding_length=192, repetition_penalty=1.1)[0].hypotheses[0]
  return destination.decode(result).strip()

 def synthesize(self, text, language):
  audio = self.tts[language].generate(text, sid=0, speed=1.0)
  if len(audio.samples)==0: raise RuntimeError('Empty synthesized audio')
  return resample(audio.samples, audio.sample_rate, 24000)

 def interpret(self, text, target):
  start=time.monotonic()
  translated=self.translate(text,target)
  translated_at=time.monotonic()
  audio=self.synthesize(translated,target)
  if len(audio)>24000*20: raise RuntimeError('Output audio too long')
  return Interpretation(audio,translated,translated_at-start,time.monotonic()-translated_at)
