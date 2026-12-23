"""Convert original Marian OPUS weights locally; no Torch or external inference."""
from pathlib import Path
import os,subprocess
root=Path(os.environ.get('VOHIVE_TRANSLATION_MODELS','/data/models'))
for pair in ['mt-en-zh','mt-zh-en']:
 p=root/pair
 if not (p/'ct2'/'model.bin').is_file():
  subprocess.run(['ct2-opus-mt-converter','--model_dir',str(p),'--output_dir',str(p/'ct2'),'--quantization','int8'],check=True)
print('Both OPUS models converted to CPU int8')
