#include <cstdint>

#include <ZXing/BarcodeFormat.h>
#include <ZXing/ImageView.h>
#include <ZXing/ReadBarcode.h>
#include <ZXing/ReaderOptions.h>
#include <ZXing/Result.h>
#include <ZXing/Error.h>

#include <cstdlib>
#include <cstring>
#include <exception>
#include <string>

namespace {

char* dupCString(const std::string& value)
{
	char* out = static_cast<char*>(std::malloc(value.size() + 1));
	if (out == nullptr) {
		return nullptr;
	}
	std::memcpy(out, value.c_str(), value.size() + 1);
	return out;
}

void setError(char** out_error, const std::string& message)
{
	if (out_error == nullptr) {
		return;
	}
	*out_error = dupCString(message);
}

} // namespace

// Минимальный C ABI, который вызывает Go-код через cgo.
extern "C" int zxing_read_first_barcode(const uint8_t* data, int width, int height,
	char** out_text, char** out_format, char** out_error)
{
	if (out_text != nullptr) {
		*out_text = nullptr;
	}
	if (out_format != nullptr) {
		*out_format = nullptr;
	}
	if (out_error != nullptr) {
		*out_error = nullptr;
	}

	if (data == nullptr || width <= 0 || height <= 0) {
		setError(out_error, "invalid image buffer");
		return 0;
	}

	try {
		ZXing::ImageView image(data, width, height, ZXing::ImageFormat::Lum);
		auto options = ZXing::ReaderOptions()
			.setFormats(ZXing::BarcodeFormat::PDF417)
			.setTryHarder(true)
			.setTryRotate(true)
			.setTryInvert(true);

		auto first = ZXing::ReadBarcode(image, options);
		if (!first.isValid()) {
			auto msg = ZXing::ToString(first.error());
			if (msg.empty()) {
				msg = "no PDF417 barcode found";
			}
			setError(out_error, msg);
			return 0;
		}

		std::string text = first.text();
		std::string format = ZXing::ToString(first.format());
		if (text.empty()) {
			setError(out_error, "decoded barcode text is empty");
			return 0;
		}

		if (out_text != nullptr) {
			*out_text = dupCString(text);
			if (*out_text == nullptr) {
				setError(out_error, "malloc failed for result text");
				return 0;
			}
		}
		if (out_format != nullptr) {
			*out_format = dupCString(format);
			if (*out_format == nullptr) {
				if (out_text != nullptr && *out_text != nullptr) {
					std::free(*out_text);
					*out_text = nullptr;
				}
				setError(out_error, "malloc failed for result format");
				return 0;
			}
		}

		return 1;
	} catch (const std::exception& ex) {
		setError(out_error, ex.what());
		return 0;
	} catch (...) {
		setError(out_error, "unknown C++ exception");
		return 0;
	}
}




