import unittest
import numpy as np
from engine import InputResampler

class ResamplingTests(unittest.TestCase):
 def test_fragmentation_preserves_filter_history_and_sample_clock(self):
  samples=np.random.default_rng(7).normal(0,.1,24000).astype(np.float32)
  whole=InputResampler().accept(samples)
  stream=InputResampler();pieces=[stream.accept(samples[at:at+37]) for at in range(0,len(samples),37)]
  split=np.concatenate(pieces)
  self.assertEqual(len(whole),16000);self.assertEqual(len(split),16000)
  np.testing.assert_allclose(whole,split,atol=1e-7)
 def test_high_frequency_is_filtered_before_downsampling(self):
  samples=np.sin(2*np.pi*10000*np.arange(24000)/24000).astype(np.float32)
  out=InputResampler().accept(samples)
  self.assertLess(np.sqrt(np.mean(out[100:]**2)),.01)
if __name__=='__main__':unittest.main()

class SegmentationTests(unittest.TestCase):
 def test_preroll_keeps_quiet_onset_without_repeating_previous_phrase(self):
  from types import SimpleNamespace
  from engine import Engine
  class Vad:
   def __init__(self): self.segments=[SimpleNamespace(start=8000,samples=np.ones(4000)),SimpleNamespace(start=14000,samples=np.ones(4000))]
   def empty(self):return not self.segments
   @property
   def front(self):return self.segments[0]
   def pop(self):self.segments.pop(0)
  captured=[];engine=Engine.__new__(Engine)
  def recognize(samples,rate):captured.append(samples.copy());return 'fixture'
  engine.recognize=recognize
  history=np.arange(24000,dtype=np.float32)/24000
  stream=SimpleNamespace(vad=Vad(),resampler=InputResampler(),pending=np.empty(0,dtype=np.float32),history=history,total=24000,consumed_end=0)
  engine.feed(stream,np.empty(0,dtype=np.float32))
  np.testing.assert_array_equal(captured[0],history[:12000])
  np.testing.assert_array_equal(captured[1],history[12000:18000])
