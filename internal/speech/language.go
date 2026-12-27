package speech

func languageName(code string) string {
	names := map[string]string{
		"af": "Afrikaans", "ar": "Arabic", "az": "Azerbaijani", "be": "Belarusian",
		"bg": "Bulgarian", "bn": "Bengali", "bs": "Bosnian", "ca": "Catalan", "cs": "Czech",
		"cy": "Welsh", "da": "Danish", "de": "German", "el": "Greek", "en": "English",
		"es": "Spanish", "et": "Estonian", "fa": "Persian", "fi": "Finnish", "fr": "French",
		"gl": "Galician", "he": "Hebrew", "hi": "Hindi", "hr": "Croatian", "hu": "Hungarian",
		"hy": "Armenian", "id": "Indonesian", "is": "Icelandic", "it": "Italian",
		"ja": "Japanese", "jw": "Javanese", "ka": "Georgian", "kk": "Kazakh", "kn": "Kannada",
		"ko": "Korean", "lt": "Lithuanian", "lv": "Latvian", "mi": "Maori", "mk": "Macedonian",
		"ml": "Malayalam", "mr": "Marathi", "ms": "Malay", "ne": "Nepali", "nl": "Dutch",
		"no": "Norwegian", "pa": "Punjabi", "pl": "Polish", "pt": "Portuguese",
		"ro": "Romanian", "ru": "Russian", "sk": "Slovak", "sl": "Slovenian", "sq": "Albanian",
		"sr": "Serbian", "sv": "Swedish", "sw": "Swahili", "ta": "Tamil", "te": "Telugu",
		"th": "Thai", "tl": "Tagalog", "tr": "Turkish", "uk": "Ukrainian", "ur": "Urdu",
		"uz": "Uzbek", "vi": "Vietnamese", "yi": "Yiddish", "yue": "Cantonese", "zh": "Chinese",
	}

	if name, found := names[code]; found {
		return name
	}

	return code
}
