import os

from fastapi import FastAPI
from pymongo import MongoClient

api = FastAPI()
db = MongoClient(os.environ['MONGO_URL']).items
FRONTEND = os.getenv('FRONTEND_URL', 'http://localhost:3000')
