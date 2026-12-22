#[tokio::main]
async fn main() {
    let db = std::env::var("DATABASE_URL").expect("DATABASE_URL");
    let key = std::env::var("MAPBOX_TOKEN").unwrap();
    let listener = tokio::net::TcpListener::bind("127.0.0.1:3000").await.unwrap();
    println!("{db}{key}{listener:?}");
}
