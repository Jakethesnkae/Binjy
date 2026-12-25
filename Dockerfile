FROM python:3.13-alpine
WORKDIR /app
COPY app.py servers.py index.html ui.js hls.js hls.LICENSE ./
USER nobody
EXPOSE 8000
CMD ["python3", "app.py"]
