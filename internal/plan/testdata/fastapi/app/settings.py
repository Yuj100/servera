from pydantic_settings import BaseSettings


class Settings(BaseSettings):
    database_url: str
    secret_key: str
    weather_api_key: str
    page_size: int = 20


settings = Settings()
