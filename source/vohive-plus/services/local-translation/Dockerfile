FROM debian:bookworm-slim
RUN apt-get update && apt-get install -y --no-install-recommends python3 python3-venv ca-certificates libgomp1 libsndfile1 libespeak-ng1 && rm -rf /var/lib/apt/lists/*
RUN python3 -m venv /opt/translation
ENV PATH="/opt/translation/bin:$PATH" PYTHONUNBUFFERED=1 OMP_NUM_THREADS=1 OPENBLAS_NUM_THREADS=1 HF_HUB_OFFLINE=1 PYTHONDONTWRITEBYTECODE=1
WORKDIR /app
COPY requirements.txt requirements.lock ./
RUN pip install --no-cache-dir -r requirements.lock
COPY . ./
ENV VOHIVE_TRANSLATION_MODELS=/data/models
CMD ["python", "server.py"]
