import asyncio, base64, unittest
from types import SimpleNamespace
import numpy as np
from aiohttp import WSServerHandshakeError
from aiohttp.test_utils import TestClient, TestServer
from engine import MODEL_NAME
from server import create_app

class FakeEngine:
 def __init__(self): self.calls=[]
 def new_stream(self): return object()
 def feed(self,stream,samples): return 'fixture phrase' if np.any(samples) else None
 def interpret(self,text,target):
  self.calls.append((text,target))
  return SimpleNamespace(audio=np.ones(9600,dtype=np.float32)*.1)

class LocalProtocolTests(unittest.IsolatedAsyncioTestCase):
 async def asyncSetUp(self):
  self.engine=FakeEngine();self.client=TestClient(TestServer(create_app(self.engine)))
  await self.client.start_server()
 async def asyncTearDown(self): await self.client.close()
 async def connect(self,target='zh'):
  ws=await self.client.ws_connect('/v1/realtime/translations?model='+MODEL_NAME)
  self.assertEqual((await ws.receive_json())['type'],'session.created')
  await ws.send_json({'type':'session.update','session':{'audio':{'output':{'language':target}}}})
  self.assertEqual((await ws.receive_json())['type'],'session.updated')
  return ws
 async def test_directions_and_paced_pcm(self):
  for target in ('zh','en'):
   ws=await self.connect(target)
   await ws.send_json({'type':'session.input_audio_buffer.append','audio':base64.b64encode(np.ones(2400,dtype='<i2').tobytes()).decode()})
   start=asyncio.get_running_loop().time()
   first=await ws.receive_json(timeout=2);second=await ws.receive_json(timeout=2)
   self.assertEqual(first['type'],'session.output_audio.delta')
   self.assertEqual(len(base64.b64decode(first['delta'])),9600)
   self.assertGreaterEqual(asyncio.get_running_loop().time()-start,.18)
   self.assertEqual(second['type'],'session.output_audio.delta')
   await ws.close()
  self.assertEqual([x[1] for x in self.engine.calls],['zh','en'])
 async def test_capacity_origin_and_model(self):
  sockets=[await self.connect(),await self.connect('en')]
  with self.assertRaises(WSServerHandshakeError) as result:
   await self.client.ws_connect('/v1/realtime/translations?model='+MODEL_NAME)
  self.assertEqual(result.exception.status,503)
  for ws in sockets:await ws.close()
  with self.assertRaises(WSServerHandshakeError) as result:
   await self.client.ws_connect('/v1/realtime/translations?model='+MODEL_NAME,headers={'Origin':'https://example.invalid'})
  self.assertEqual(result.exception.status,403)
  with self.assertRaises(WSServerHandshakeError):
   await self.client.ws_connect('/v1/realtime/translations?model=unknown')
 async def test_invalid_audio_does_not_reach_model(self):
  ws=await self.connect()
  await ws.send_json({'type':'session.input_audio_buffer.append','audio':'not base64'})
  result=await ws.receive_json(timeout=2)
  self.assertEqual(result['type'],'error');self.assertEqual(self.engine.calls,[])
  await ws.close()
 async def test_disconnect_releases_capacity(self):
  ws=await self.connect();await ws.close()
  for _ in range(20):
   status=await (await self.client.get('/health')).json()
   if status['active_streams']==0:break
   await asyncio.sleep(.01)
  self.assertEqual(status['active_streams'],0)


class NativePrivacyTests(unittest.TestCase):
 def test_native_diagnostics_are_discarded_and_descriptor_restored(self):
  import os,tempfile
  from server import infer
  saved=os.dup(2)
  try:
   with tempfile.TemporaryFile() as output:
    os.dup2(output.fileno(),2)
    infer(lambda:os.write(2,b'fixture-sensitive-utterance'))
    os.write(2,b'after')
    output.seek(0)
    self.assertEqual(output.read(),b'after')
  finally:
   os.dup2(saved,2);os.close(saved)

if __name__=='__main__':unittest.main()
