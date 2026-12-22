from fastapi import FastAPI
from sqlalchemy import text
from sqlalchemy.ext.asyncio import create_async_engine

from .settings import settings

app = FastAPI()
engine = create_async_engine(settings.database_url)


@app.get("/")
async def index():
    async with engine.connect() as db:
        version = (await db.execute(text("select 'Postgres'"))).scalar()
    return {"message": f"Hello from FastAPI with {version}"}
