// Wait for DOM content to be fully loaded before accessing elements

let canvasRef = null
let verseBlobUrl = null

document.addEventListener('DOMContentLoaded', () => {
  const shareDialog = document.querySelector('.share-dialog')
  addCloseDialogEventListener(shareDialog)
  addShareButtonEventListener()
  addShareAsImageButtonEventListener(shareDialog)
  addShareImageButtonEventListener(shareDialog)
  addDownloadImageButtonEventListener()
  addReloadButtonEventListener()
})

const addCloseDialogEventListener = (shareDialog) => {
  const closeDialogButton = document.querySelector('.close-dialog')
  if (!closeDialogButton) {
    return
  }

  closeDialogButton.addEventListener('click', () => {
    shareDialog.style.display = 'none'
  })
}

const addShareButtonEventListener = () => {
  const shareButton = document.querySelector('.share-button')
  if (!shareButton) {
    return
  }

  shareButton.addEventListener('click', async (event) => {
    // Prevent default link navigation
    event.preventDefault()

    // Get the current verse content
    const verseTitle = document.querySelector(
      '.daily-verse-chapter'
    ).textContent
    const verseContent = document
      .querySelector('.daily-verse-content')
      .textContent.trim()

    // Prepare share data
    const shareData = {
      title: 'The Iron Scripture',
      text: `${verseTitle}\n\n${verseContent}\n\n#TheIronScripture`,
      url: window.location.href,
    }

    // Use the Web Share API if available
    if (navigator.share) {
      try {
        await navigator.share(shareData)
        console.log('Verse shared successfully')
      } catch (err) {
        console.log('Error sharing:', err)
        // Fall back to clipboard copy if sharing fails
        fallbackShare(shareData)
      }
    } else {
      // Fall back to clipboard copy for browsers without share API
      fallbackShare(shareData)
    }
  })
}

// Fallback function to copy text to clipboard
const fallbackShare = (shareData) => {
  // Create a textarea to copy text
  const textarea = document.createElement('textarea')
  textarea.value = `${shareData.text}\n${shareData.url}`
  textarea.style.position = 'fixed'
  document.body.appendChild(textarea)
  textarea.select()

  try {
    document.execCommand('copy')
    showToast('Verse copied to clipboard!')
  } catch (err) {
    console.error('Failed to copy:', err)
    showToast('Could not share verse. Please try again.', 'error')
  }

  document.body.removeChild(textarea)
}

// Fallback for older browsers or if Clipboard API fails
fallbackClipboardCopy = (shareDialog) => {
  try {
    // Try the deprecated execCommand method
    const img = document.createElement('img')
    img.src = verseBlobUrl
    img.style.position = 'absolute'
    img.style.left = '-9999px'

    document.body.appendChild(img)

    // Create a range and selection
    const range = document.createRange()
    range.selectNode(img)
    const selection = window.getSelection()
    selection.removeAllRanges()
    selection.addRange(range)

    const successful = document.execCommand('copy')
    if (successful) {
      showToast('Image copied to clipboard!', 'success')
      shareDialog.style.display = 'none'
    } else {
      showToast('Could not copy image. Try downloading instead.', 'error')
    }

    // Clean up
    selection.removeAllRanges()
    document.body.removeChild(img)
  } catch (err) {
    console.error('Fallback clipboard copy failed:', err)
    showToast('Could not copy image. Try downloading instead.', 'error')
  }
}

const addShareAsImageButtonEventListener = (shareDialog) => {
  const shareAsImageButton = document.querySelector('.share-as-image-button')
  if (!shareAsImageButton) {
    return
  }
  shareAsImageButton.addEventListener('click', async (event) => {
    // Prevent default link navigation
    event.preventDefault()

    await generateVerseImage()
    shareDialog.style.display = 'flex'
  })
}

// Image generation and sharing
// Generate verse image
async function generateVerseImage() {
  // Prepare the hidden element for capturing
  const verseForImage = document.getElementById('dailyVerse')
  const imagePreview = document.querySelector('.image-preview')

  try {
    // Use html2canvas to create an image
    const canvas = await html2canvas(verseForImage, {
      backgroundColor: '#1E1E1E',
      scale: 2, // Higher resolution
      logging: false,
      useCORS: true,
      onclone: (clonedDoc) => {
        const logoElement = document.createElement('div')
        logoElement.className = 'app-logo'
        logoElement.style.color = '#f5f5f5'
        logoElement.innerHTML = `The <span class="app-name-highlight">Iron</span> Scriptures`
        clonedDoc.getElementById('dailyVerse').append(logoElement)
      },
    })

    canvasRef = canvas

    // Convert canvas to blob
    canvas.toBlob((blob) => {
      // Create object URL from blob
      if (verseBlobUrl) {
        URL.revokeObjectURL(verseBlobUrl)
      }
      verseBlobUrl = URL.createObjectURL(blob)

      // Update image preview
      imagePreview.src = verseBlobUrl
    }, 'image/png')
  } catch (err) {
    console.error('Error generating image:', err)
    showToast('Could not generate image. Please try again.', 'error')
  }
}

// Download image function
const addDownloadImageButtonEventListener = () => {
  const downloadImageButton = document.querySelector('.download-image')
  if (!downloadImageButton) {
    return
  }
  downloadImageButton.addEventListener('click', () => {
    if (!verseBlobUrl) return

    const downloadLink = document.createElement('a')
    downloadLink.href = verseBlobUrl
    downloadLink.download = 'iron-scripture-verse.png'
    document.body.appendChild(downloadLink)
    downloadLink.click()
    document.body.removeChild(downloadLink)
  })
}

// Share image function
const addShareImageButtonEventListener = (shareDialog) => {
  const downloadImageButton = document.querySelector('.download-image')
  const shareImageButton = document.querySelector('.share-image')
  if (!shareImageButton || !downloadImageButton) {
    return
  }

  shareImageButton.addEventListener('click', async () => {
    if (!verseBlobUrl) return

    // Fetch the blob from the object URL
    const response = await fetch(verseBlobUrl)
    const blob = await response.blob()

    // Check if Web Share API supports sharing files
    if (navigator.share && navigator.canShare) {
      const shareData = {
        title: 'Iron Scripture Verse',
        files: [
          new File([blob], 'iron-scripture-verse.png', { type: 'image/png' }),
        ],
      }

      if (navigator.canShare(shareData)) {
        try {
          await navigator.share(shareData)
          console.log('Image shared successfully')
          shareDialog.style.display = 'none'
        } catch (err) {
          console.error('Error sharing image:', err)
          // If sharing fails, offer download instead
          downloadImageButton.click()
        }
      } else {
        // If sharing files is not supported, offer download instead
        copyToClipboard(shareDialog)
      }
    } else {
      // If Web Share API is not available, offer download instead
      copyToClipboard(shareDialog)
    }
  })
}

const copyToClipboard = (shareDialog) => {
  try {
    // Try the modern Clipboard API first
    if (navigator.clipboard && navigator.clipboard.write) {
      canvasRef.toBlob(async (blob) => {
        try {
          const item = new ClipboardItem({ 'image/png': blob })
          await navigator.clipboard.write([item])
          showToast('Image copied to clipboard!', 'success')
          shareDialog.style.display = 'none'
        } catch (err) {
          console.error('Error using Clipboard API:', err)
          fallbackClipboardCopy(shareDialog)
        }
      })
    } else {
      fallbackClipboardCopy(shareDialog)
    }
  } catch (err) {
    console.error('Error copying to clipboard:', err)
    fallbackClipboardCopy(shareDialog)
  }
}

// Show toast notification
const showToast = (message, type = 'success') => {
  const toast = document.querySelector('.toast')
  const toastMessage = document.querySelector('.toast-message')

  toastMessage.textContent = message
  toast.className = `toast ${type}`
  toast.style.display = 'flex'

  setTimeout(() => {
    toast.style.display = 'none'
  }, 3000)
}

const addReloadButtonEventListener = () => {
  // Get the reload button element
  const reloadButton = document.getElementById('reload-button')
  if (!reloadButton) {
    return
  }

  // Add click event listener to reload the page
  reloadButton.addEventListener('click', function () {
    // Show a brief loading state on the button
    reloadButton.innerHTML = '<i class="fas fa-sync fa-spin"></i> Reloading...'
    reloadButton.disabled = true

    // Small delay to show loading state before reload
    setTimeout(function () {
      window.location.reload()
    }, 500)
  })
}
