#include <fmt/format.h>

int main() {
  auto message = fmt::format("Hello from {}!", "Tine");
  fmt::print("{}\n", message);
  return message == "Hello from Tine!" ? 0 : 1;
}
